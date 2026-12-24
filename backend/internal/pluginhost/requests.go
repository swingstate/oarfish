package pluginhost

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ViewRequest is one view the page asks for. Page is set for a section,
// Object and Ref for the view of an object action, Cursor for the next part
// of a table.
type ViewRequest struct {
	ID, Point, View string
	Page            string
	Object, Ref     string
	Cursor          string
}

// ViewAnswer is a checked answer.
type ViewAnswer struct {
	Elements []contract.Elem
	At       time.Time
	Stale    bool
}

var reRef = regexp.MustCompile(`^[A-Za-z0-9@:._/-]{1,200}$`)

// View asks the plugin for a view. The contribution must be in its manifest;
// the answer is checked against the rules of the point and cached.
func (h *Host) View(ctx context.Context, r ViewRequest) (ViewAnswer, error) {
	pl, m, err := h.ready(r.ID)
	if err != nil {
		return ViewAnswer{}, err
	}
	point, args, err := viewTarget(m, r)
	if err != nil {
		return ViewAnswer{}, err
	}
	if !h.pageViewAllowed(r.ID, m, r) {
		return ViewAnswer{}, ErrContribution
	}
	key := "view\x00" + r.ID + "\x00" + r.Point + "\x00" + r.View + "\x00" + r.Page + "\x00" + r.Object + "\x00" + r.Ref + "\x00" + r.Cursor
	keep := time.Duration(0)
	if r.Point == contract.PointDashboardCard {
		keep = CardStaleAfter
	}
	res := h.cache.get(r.ID, key, minAge(r.Point), keep, func() (any, error) {
		cid := h.cfg.NewCID()
		req := map[string]any{"type": "view", "cid": cid, "point": point, "view": r.View, "args": args}
		out, err := h.exchangeWith(ctx, r.ID, exchange{kind: "view", cid: cid, request: req, point: point,
			granted: pl.Granted, timeout: h.viewDeadline(r.Point)}, h.answerRules(m, point))
		if err != nil {
			return nil, err
		}
		h.offer(r.ID, point, out.elements)
		return out.elements, nil
	})
	if res.Err != nil {
		return ViewAnswer{}, res.Err
	}
	return ViewAnswer{Elements: res.Val.([]contract.Elem), At: res.At, Stale: res.Stale}, nil
}

// viewTarget finds the contribution and returns the point the plugin is asked
// at and the arguments. The view of an object action is a view at the point
// page with the object and its reference (A5).
func viewTarget(m *manifest.Manifest, r ViewRequest) (string, map[string]string, error) {
	args := map[string]string{}
	if r.Cursor != "" {
		if r.Point != contract.PointPage || len(r.Cursor) > contract.MaxCursorChars || !contract.Plain(r.Cursor, contract.MaxCursorChars) {
			return "", nil, ErrBadRequest
		}
		args["cursor"] = r.Cursor
	}
	for _, c := range m.Contributions {
		if c.Point != r.Point || c.View == "" {
			continue
		}
		// a page has further views, reached by its own link_internal
		// (C-7: 8 views; pageViewAllowed counts them)
		if c.View != r.View && !(r.Point == contract.PointPage && reView.MatchString(r.View)) {
			continue
		}
		switch r.Point {
		case contract.PointPage, contract.PointDashboardCard, contract.PointSettingsSection:
			if r.Page == "" && r.Object == "" && r.Ref == "" {
				return r.Point, args, nil
			}
		case contract.PointSection:
			if c.Page == r.Page && r.Object == "" && r.Ref == "" {
				return r.Point, args, nil
			}
		case contract.PointObjectAction:
			if c.Object == r.Object && reRef.MatchString(r.Ref) && r.Page == "" && r.Cursor == "" {
				args["object"], args["ref"] = r.Object, r.Ref
				return contract.PointPage, args, nil
			}
		}
	}
	return "", nil, ErrContribution
}

// ready checks that the plugin may run now.
func (h *Host) ready(id string) (Plugin, *manifest.Manifest, error) {
	h.mu.Lock()
	_, known := h.defs[id]
	sys := h.system
	h.mu.Unlock()
	if !known {
		return Plugin{}, nil, ErrUnknown
	}
	if sys != SystemOK {
		return Plugin{}, nil, ErrSystem
	}
	p, ok := h.runnable(id)
	if !ok {
		return Plugin{}, nil, ErrNotRunnable
	}
	return p, p.Manifest, nil
}

// exchangeWith gets the process and runs one exchange on it.
func (h *Host) exchangeWith(ctx context.Context, id string, x exchange, rules contract.AnswerRules) (outcome, error) {
	p, err := h.get(ctx, id)
	if err != nil {
		return outcome{}, err
	}
	defer h.release(p)
	return h.run(ctx, p, x, rules)
}

// viewDeadline is the time budget of table C-7: 5 s for a page, 3 s for a
// section, a settings section, a card, the view of an object action and a
// provider.
func (h *Host) viewDeadline(point string) time.Duration {
	if h.cfg.viewDeadline > 0 {
		return h.cfg.viewDeadline
	}
	if point == contract.PointPage {
		return contract.Limits.BudgetPage
	}
	return contract.Limits.BudgetOther
}

var reView = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// pageViewAllowed counts the distinct views of a plugin's page: at most
// contract.Limits.PageViews, the manifest's view among them.
func (h *Host) pageViewAllowed(id string, m *manifest.Manifest, r ViewRequest) bool {
	if r.Point != contract.PointPage {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pageViews == nil {
		h.pageViews = map[string]map[string]bool{}
	}
	seen := h.pageViews[id]
	if seen == nil {
		seen = map[string]bool{}
		for _, c := range m.Contributions {
			if c.Point == contract.PointPage {
				seen[c.View] = true
			}
		}
		h.pageViews[id] = seen
	}
	if seen[r.View] {
		return true
	}
	if len(seen) >= contract.Limits.PageViews {
		return false
	}
	seen[r.View] = true
	return true
}

func (h *Host) actionDeadline() time.Duration {
	if h.cfg.actionDeadline > 0 {
		return h.cfg.actionDeadline
	}
	return ActionDeadline
}

// An offer is an action the plugin offered in a checked answer: only those
// can be started (with their fixed arguments, and for a form its fields).
type offer struct {
	point  string
	fixed  map[string]string
	fields map[string]contract.FormField
}

const maxOffers = 64

// offer remembers the actions of an answer.
func (h *Host) offer(id, point string, elems []contract.Elem) {
	found := map[string]offer{}
	var walk func(es []contract.Elem)
	add := func(e *contract.Elem) {
		if e == nil || e.Action == "" {
			return
		}
		o := offer{point: point, fixed: maps.Clone(e.Args), fields: map[string]contract.FormField{}}
		for _, f := range e.Fields {
			o.fields[f.Name] = f
		}
		found[e.Action] = o
	}
	walk = func(es []contract.Elem) {
		for i := range es {
			e := &es[i]
			add(e)
			add(e.Button)
			for _, r := range e.TableRows {
				for j := range r.Actions {
					add(&r.Actions[j])
				}
			}
			walk(e.Children)
		}
	}
	walk(elems)
	if len(found) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.offers == nil {
		h.offers = map[string]map[string]offer{}
	}
	o := h.offers[id]
	if o == nil || len(o)+len(found) > maxOffers {
		o = map[string]offer{}
		h.offers[id] = o
	}
	maps.Copy(o, found)
}

// ActionRequest is one action the person started.
type ActionRequest struct {
	ID, Point, Name string
	Object, Ref     string // an object action
	Args            map[string]string
	// Grant is the admin grant (admin mode) for the calls that change
	// something; "" when the person is not in admin mode.
	Grant string
}

// Action runs an action of the plugin. It is never cached, and it forgets
// the plugin's cached answers.
func (h *Host) Action(ctx context.Context, r ActionRequest) ([]contract.Elem, error) {
	pl, m, err := h.ready(r.ID)
	if err != nil {
		return nil, err
	}
	point, args, err := h.actionTarget(m, r)
	if err != nil {
		return nil, err
	}
	defer h.cache.dropPlugin(r.ID)
	cid := h.cfg.NewCID()
	req := map[string]any{"type": "action", "cid": cid, "point": point, "name": r.Name, "args": args}
	out, err := h.exchangeWith(ctx, r.ID, exchange{kind: "action", cid: cid, request: req, point: point,
		granted: pl.Granted, grant: r.Grant, timeout: h.actionDeadline()}, h.answerRules(m, point))
	if err != nil {
		return nil, err
	}
	h.offer(r.ID, point, out.elements)
	return out.elements, nil
}

func (h *Host) actionTarget(m *manifest.Manifest, r ActionRequest) (string, map[string]string, error) {
	if len(r.Args) > contract.MaxArgs {
		return "", nil, ErrBadRequest
	}
	for k, v := range r.Args {
		if !reArgName.MatchString(k) || !contract.Plain(v, contract.MaxArgChars) {
			return "", nil, ErrBadRequest
		}
	}
	if r.Point == contract.PointObjectAction {
		for _, c := range m.Contributions {
			if c.Point == r.Point && c.Action != "" && c.Action == r.Name && c.Object == r.Object && reRef.MatchString(r.Ref) && len(r.Args) == 0 {
				return contract.PointPage, map[string]string{"object": r.Object, "ref": r.Ref}, nil
			}
		}
		return "", nil, ErrContribution
	}
	h.mu.Lock()
	o, ok := h.offers[r.ID][r.Name]
	h.mu.Unlock()
	if !ok || o.point != r.Point {
		return "", nil, ErrContribution
	}
	args := map[string]string{}
	for k, v := range o.fixed {
		if got, has := r.Args[k]; has && got != v {
			return "", nil, ErrBadRequest
		}
		args[k] = v
	}
	for k, v := range r.Args {
		if _, fixed := o.fixed[k]; fixed {
			continue
		}
		f, isField := o.fields[k]
		if !isField || !fieldValue(f, v) {
			return "", nil, ErrBadRequest
		}
		args[k] = v
	}
	for name, f := range o.fields {
		if _, has := args[name]; f.Required && !has {
			return "", nil, ErrBadRequest
		}
	}
	return r.Point, args, nil
}

// fieldValue is the core's check of a form value (the plugin checks again).
func fieldValue(f contract.FormField, v string) bool {
	limit := contract.MaxFieldChars
	if f.MaxLength > 0 && f.MaxLength < limit {
		limit = f.MaxLength
	}
	if len([]rune(v)) > limit {
		return false
	}
	switch f.Kind {
	case "select":
		return slices.ContainsFunc(f.Options, func(o contract.FormOption) bool { return o.Value == v })
	case "toggle":
		return v == "true" || v == "false"
	case "number":
		n, ok := parseInt(v)
		return ok && (f.Min == nil || n >= *f.Min) && (f.Max == nil || n <= *f.Max)
	}
	if re := contract.Patterns[f.PatternID]; re != nil && v != "" && !re.MatchString(v) {
		return false
	}
	return true
}

func parseInt(s string) (int64, bool) {
	v, err := strictjson.Parse([]byte(s), 1)
	if err != nil || v.Kind != strictjson.Number {
		return 0, false
	}
	n, err := v.Int("", -1<<53, 1<<53)
	return n, err == nil
}

// ProviderAnswer is the typed answer of a provider contract.
type ProviderAnswer struct {
	Data  any
	At    time.Time
	Stale bool
}

// providerChecks decode the data of a provider answer per contract and
// version (contract section 11). A contract without a check here is not
// built.
var providerChecks = map[string]func(*strictjson.Value) (any, bool){
	"diagnostic.probe/1/state":      checkDiagnosticState,
	"network.connectivity/1/state":  checkConnectivityState,
	"network.connectivity/1/claims": checkConnectivityClaims,
}

// DiagnosticState is the answer of diagnostic.probe v1, request state.
type DiagnosticState struct {
	State   string `json:"state"`
	Version string `json:"version"`
}

var reVersion = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-[0-9a-z.]{1,32})?$`)

func checkDiagnosticState(v *strictjson.Value) (any, bool) {
	names := []string{"state", "version"}
	f, err := v.Fields("", names, names)
	if err != nil {
		return nil, false
	}
	st, e1 := f["state"].Text("")
	ver, e2 := f["version"].Text("")
	if e1 != nil || e2 != nil || (st != "ready" && st != "degraded") || !reVersion.MatchString(ver) {
		return nil, false
	}
	return DiagnosticState{State: st, Version: ver}, true
}

// Forget drops the kept answers of a plugin, after something it shows was
// changed outside its own actions.
func (h *Host) Forget(id string) { h.cache.dropPlugin(id) }

// Provider asks the plugin's provider for one request of a contract it
// declares. The answer is checked by the contract's own decoder.
func (h *Host) Provider(ctx context.Context, id, contractID, request string) (ProviderAnswer, error) {
	pl, m, err := h.ready(id)
	if err != nil {
		return ProviderAnswer{}, err
	}
	var version int
	for _, c := range m.Contributions {
		if c.Point == contract.PointProvider && c.Contract == contractID {
			version = c.ContractVersion
		}
	}
	pc, known := contract.LookupProviderContract(contractID)
	check := providerChecks[contractID+"/"+itoa(version)+"/"+request]
	if version == 0 || !known || pc.Version != version || check == nil || !slices.Contains(pl.Granted, pc.Needs) {
		return ProviderAnswer{}, ErrContribution
	}
	key := "provider\x00" + id + "\x00" + contractID + "\x00" + request
	res := h.cache.get(id, key, MinAgeProvider, 0, func() (any, error) {
		cid := h.cfg.NewCID()
		req := map[string]any{"type": "provider", "cid": cid, "contract": contractID, "request": request, "args": map[string]string{}}
		out, err := h.exchangeWith(ctx, id, exchange{kind: "provider", cid: cid, request: req,
			granted: pl.Granted, timeout: h.viewDeadline(contract.PointProvider)}, contract.AnswerRules{})
		if err != nil {
			return nil, err
		}
		d, ok := check(out.data)
		if !ok {
			h.fail(id, audit.Failed)
			return nil, ErrPlugin
		}
		return d, nil
	})
	if res.Err != nil {
		return ProviderAnswer{}, res.Err
	}
	return ProviderAnswer{Data: res.Val, At: res.At, Stale: res.Stale}, nil
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// The operations of the page "Erweiterungen" (ADR 0015 P6, specification 7.3).
const (
	ManageInstall    = "install"
	ManageApprove    = "approve"
	ManageActivate   = "activate"
	ManageDeactivate = "deactivate"
	ManageRemove     = "remove"      // and delete its data (the default)
	ManageRemoveKeep = "remove_keep" // keep its data
	ManageRetry      = "retry"
)

// ManageOps is the closed set.
var ManageOps = []string{ManageInstall, ManageApprove, ManageActivate, ManageDeactivate, ManageRemove, ManageRemoveKeep, ManageRetry}

// Manage runs one operation of the page. grant is the admin grant; retry
// needs none and is not sent to the broker. The registry is read again after
// it. Install grants exactly the manifest's capabilities, approve the
// missing ones: the person saw them in the dialog.
func (h *Host) Manage(ctx context.Context, id, op, grant string) brokerclient.Code {
	h.mu.Lock()
	_, known := h.defs[id]
	h.mu.Unlock()
	if !known || !slices.Contains(ManageOps, op) {
		return brokerclient.CodeBadRequest
	}
	if op == ManageRetry {
		h.Retry(id)
		h.cache.dropPlugin(id)
		return brokerclient.CodeSuccess
	}
	if h.cfg.Broker == nil || !h.cfg.Broker.Available() {
		return brokerclient.CodeUnavailable
	}
	h.refresh(ctx, true)
	p, known := h.Plugin(id)
	if !known {
		return brokerclient.CodeBadRequest // a diagnostic plugin that is not installed (D-C151)
	}
	var a brokerclient.Answer
	cid := h.cfg.NewCID()
	switch op {
	case ManageInstall:
		if p.State != StateAvailable || p.Manifest == nil {
			return brokerclient.CodeStateUnexpected
		}
		caps := []string{}
		for _, c := range p.Manifest.Capabilities {
			caps = append(caps, c.ID)
		}
		sort.Strings(caps)
		a = h.cfg.Broker.PluginDo(ctx, brokerclient.PluginInstall, id, caps, grant, cid)
	case ManageApprove:
		if p.State != StateNeedsApproval || len(p.Missing) == 0 {
			return brokerclient.CodeStateUnexpected
		}
		a = h.cfg.Broker.PluginDo(ctx, brokerclient.PluginGrant, id, p.Missing, grant, cid)
	case ManageActivate:
		a = h.cfg.Broker.PluginDo(ctx, brokerclient.PluginActivate, id, nil, grant, cid)
	case ManageDeactivate, ManageRemove, ManageRemoveKeep:
		h.closeLocal(id)
		bop := map[string]brokerclient.PluginOp{ManageDeactivate: brokerclient.PluginDeactivate,
			ManageRemove: brokerclient.PluginPurge, ManageRemoveKeep: brokerclient.PluginRemove}[op]
		a = h.cfg.Broker.PluginDo(ctx, bop, id, nil, grant, cid)
		if op != ManageDeactivate && (a.Code == brokerclient.CodeSuccess || a.Code == brokerclient.CodeAlreadyInState) {
			h.Retry(id)
		}
	}
	h.cache.dropPlugin(id)
	h.mu.Lock()
	delete(h.offers, id)
	h.mu.Unlock()
	h.refresh(ctx, true)
	return a.Code
}

// closeLocal closes the plugin's stream (the broker stops its unit).
func (h *Host) closeLocal(id string) {
	h.mu.Lock()
	p := h.procs[id]
	delete(h.procs, id)
	h.mu.Unlock()
	if p != nil {
		p.close()
	}
}

// ActionNeedsGrant reports whether an action of the plugin can reach a call
// that changes something: then the page asks for admin mode first.
func (h *Host) ActionNeedsGrant(id string) bool {
	p, ok := h.Plugin(id)
	if !ok {
		return false
	}
	for _, c := range h.cfg.Calls {
		if !c.Changing || c.Family == "" {
			continue
		}
		for _, g := range p.Granted {
			if g == c.Family || strings.HasPrefix(g, c.Family+":") {
				return true
			}
		}
	}
	return false
}
