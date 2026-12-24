package contract

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// The wire form of the elements of table C-4 (contract section 3; fixed by
// G8.3, D-C124 item 5). One type, Elem, is what the SDK builds, what the core
// decodes from a plugin's answer and what the core sends to the frontend. The
// decoder is strict and bounded: an answer that breaks a limit, names an
// unknown element or member, uses a key the plugin's locale files do not have
// or is not well-formed is invalid as a whole (contract section 6). Nothing is
// cut to make an answer fit.

// Elem is one element. Which members are set depends on Type; DecodeAnswer
// refuses a member that the type does not have.
type Elem struct {
	Type           string            `json:"type"`
	TextKey        string            `json:"text_key,omitempty"`
	Params         map[string]string `json:"params,omitempty"`
	Data           string            `json:"data,omitempty"`
	Tone           string            `json:"tone,omitempty"`
	LabelKey       string            `json:"label_key,omitempty"`
	TitleKey       string            `json:"title_key,omitempty"`
	DescriptionKey string            `json:"description_key,omitempty"`
	Rows           []KVRow           `json:"rows,omitempty"`
	Columns        []string          `json:"columns,omitempty"`
	TableRows      []TableRow        `json:"table_rows,omitempty"`
	Cursor         string            `json:"cursor,omitempty"`
	Value          *float64          `json:"value,omitempty"`
	ValueText      string            `json:"value_text,omitempty"`
	Level          string            `json:"level,omitempty"`
	Children       []Elem            `json:"children,omitempty"`
	Action         string            `json:"action,omitempty"`
	Args           map[string]string `json:"args,omitempty"`
	ConfirmKey     string            `json:"confirm_key,omitempty"`
	Button         *Elem             `json:"button,omitempty"`
	SubmitKey      string            `json:"submit_key,omitempty"`
	Fields         []FormField       `json:"fields,omitempty"`
	Lines          []PlanLine        `json:"lines,omitempty"`
	Operation      string            `json:"operation,omitempty"`
	PhaseKey       string            `json:"phase_key,omitempty"`
	Copy           string            `json:"copy,omitempty"`
	URL            string            `json:"url,omitempty"`
	Page           string            `json:"page,omitempty"`
	View           string            `json:"view,omitempty"`
}

// KVRow is one row of a key_value: a label key and a value that is data
// (Value) or a key of the plugin (ValueKey), never both.
type KVRow struct {
	LabelKey string `json:"label_key"`
	Value    string `json:"value,omitempty"`
	ValueKey string `json:"value_key,omitempty"`
	NoteKey  string `json:"note_key,omitempty"`
	Mono     bool   `json:"mono,omitempty"`
}

// MarshalJSON keeps an empty value: a row needs "value" or "value_key", so
// leaving it out would make an accepted answer one that is refused.
func (r KVRow) MarshalJSON() ([]byte, error) {
	type row KVRow
	if r.ValueKey != "" {
		return json.Marshal(row(r))
	}
	return json.Marshal(struct {
		row
		Value string `json:"value"`
	}{row(r), r.Value})
}

// TableRow is one row of a table: its cells (as many as the columns), an
// optional link_internal and up to 3 actions.
type TableRow struct {
	Cells   []Cell `json:"cells"`
	Link    *Elem  `json:"link,omitempty"`
	Actions []Elem `json:"actions,omitempty"`
}

// Cell is data, a key, or one status.
type Cell struct {
	Data   string `json:"data,omitempty"`
	Key    string `json:"key,omitempty"`
	Status *Elem  `json:"status,omitempty"`
}

// MarshalJSON keeps empty data, for the same reason as a KVRow.
func (c Cell) MarshalJSON() ([]byte, error) {
	type cell Cell
	if c.Key != "" || c.Status != nil {
		return json.Marshal(cell(c))
	}
	return json.Marshal(struct {
		Data string `json:"data"`
	}{c.Data})
}

// FormField is one field of a form. Value is the shown start value; a secret
// field never has one (write-only, contract 3 rule 3).
type FormField struct {
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	LabelKey  string       `json:"label_key"`
	HelpKey   string       `json:"help_key,omitempty"`
	Value     string       `json:"value,omitempty"`
	Options   []FormOption `json:"options,omitempty"`
	Required  bool         `json:"required,omitempty"`
	MaxLength int          `json:"max_length,omitempty"`
	Min       *int64       `json:"min,omitempty"`
	Max       *int64       `json:"max,omitempty"`
	PatternID string       `json:"pattern_id,omitempty"`
}

// FormOption is one closed option of a select field.
type FormOption struct {
	Value    string `json:"value"`
	LabelKey string `json:"label_key"`
}

// PlanLine is one line of a plan.
type PlanLine struct {
	Kind    string `json:"kind"`
	TextKey string `json:"text_key"`
	Data    string `json:"data"`
}

// Closed sets of the element fields (table C-4, column "Fields").
var (
	ActionTones = []string{"default", "critical"}
	FieldKinds  = []string{"text", "number", "select", "toggle", "secret"}
	PlanKinds   = []string{"package", "service", "interface", "route", "dns", "firewall", "listener", "container", "data"}
)

// Patterns are the patterns a form field may name with pattern_id: compiled
// into the core, never a free regular expression (C-4, form).
var Patterns = map[string]*regexp.Regexp{
	"simple_name": regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`),
	"digits":      regexp.MustCompile(`^[0-9]{1,18}$`),
}

// CorePages are the core page ids a link_internal may name.
var CorePages = []string{"dashboard", "device", "storage", "network", "activity", "update", "settings", "plugins"}

// Bounds of the wire form that table C-4 does not number (D-C124 item 5).
const (
	MaxParams        = 8
	MaxParamChars    = 200
	MaxArgs          = 16
	MaxArgChars      = 1024
	MaxTableActions  = 3
	MaxSelectOptions = 16
	MaxFieldChars    = 1024 // the start value of a field and a max_length
	MaxCursorChars   = 128
	MaxURLChars      = 512
	MaxMeterText     = 64
	MaxNameChars     = 32
	answerDepth      = 12 // nesting of the JSON document of one answer
)

// ErrAnswer is the one refusal of DecodeAnswer: the answer is invalid as a
// whole. It never carries the plugin's data.
var ErrAnswer = errors.New("contract: answer invalid")

// AnswerRules are what the core knows when it checks one answer.
type AnswerRules struct {
	PluginID string
	Point    string
	// HasKey reports whether a key is in both locale files of the plugin.
	HasKey func(key string) bool
	// Sentences is the largest number of sentences the text of a key has in
	// either language (for notice, at most 2).
	Sentences func(key string) int
	// LinkHosts is the list of https hosts the plugin may link (link_external).
	LinkHosts []string
}

var (
	reName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	reParam = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	reCID   = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// AnswerLimit is the size of one answer at a point (table C-7).
func AnswerLimit(point string) int {
	switch point {
	case PointDashboardCard:
		return Limits.CardAnswerBytes
	case PointSection, PointSettingsSection:
		return Limits.SectionAnswerBytes
	}
	return Limits.AnswerBytes
}

// DecodeAnswer decodes the elements of one answer (a JSON array) at the
// point of r. The result is the checked list, ready to be sent on as JSON.
func DecodeAnswer(raw []byte, r AnswerRules) ([]Elem, error) {
	if len(raw) > AnswerLimit(r.Point) {
		return nil, ErrAnswer
	}
	v, err := strictjson.Parse(raw, answerDepth)
	if err != nil {
		return nil, ErrAnswer
	}
	return DecodeElements(v, r)
}

// DecodeElements is DecodeAnswer on a parsed value.
func DecodeElements(v *strictjson.Value, r AnswerRules) ([]Elem, error) {
	p, ok := LookupPoint(r.Point)
	if !ok || len(p.Elements) == 0 || r.HasKey == nil {
		return nil, ErrAnswer
	}
	items, err := v.List("", Limits.ElementsPerAnswer)
	if err != nil || len(items) == 0 {
		return nil, ErrAnswer
	}
	d := &decoder{r: r, point: p, prefix: "plg." + r.PluginID + "."}
	out := make([]Elem, 0, len(items))
	for _, it := range items {
		e, ok := d.element(it, 1)
		if !ok {
			return nil, ErrAnswer
		}
		out = append(out, e)
	}
	if d.count > Limits.ElementsPerAnswer {
		return nil, ErrAnswer
	}
	if r.Point == PointDashboardCard && d.links > CardLinks {
		return nil, ErrAnswer
	}
	b, err := json.Marshal(out)
	if err != nil || len(b) > AnswerLimit(r.Point) {
		return nil, ErrAnswer
	}
	return out, nil
}

type decoder struct {
	r      AnswerRules
	point  Point
	prefix string
	count  int
	links  int
}

// Plain reports whether s is plain text of at most max characters: valid
// UTF-8 without control or format characters.
func Plain(s string, max int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return false
		}
	}
	return true
}

func (d *decoder) key(v *strictjson.Value) (string, bool) {
	if v == nil || v.Kind != strictjson.String {
		return "", false
	}
	k := v.Str
	tail, ok := strings.CutPrefix(k, d.prefix)
	if !ok || tail == "" || len(k) > 96 || !d.r.HasKey(k) {
		return "", false
	}
	return k, true
}

func (d *decoder) optKey(v *strictjson.Value) (string, bool) {
	if v == nil {
		return "", true
	}
	return d.key(v)
}

func str(v *strictjson.Value, max int) (string, bool) {
	if v == nil || v.Kind != strictjson.String || !Plain(v.Str, max) {
		return "", false
	}
	return v.Str, true
}

func optStr(v *strictjson.Value, max int) (string, bool) {
	if v == nil {
		return "", true
	}
	return str(v, max)
}

func closed(v *strictjson.Value, set []string) (string, bool) {
	if v == nil || v.Kind != strictjson.String || !slices.Contains(set, v.Str) {
		return "", false
	}
	return v.Str, true
}

func nameOf(v *strictjson.Value) (string, bool) {
	if v == nil || v.Kind != strictjson.String || !reName.MatchString(v.Str) {
		return "", false
	}
	return v.Str, true
}

// strMap is an object of at most max members, each a name and plain text.
func strMap(v *strictjson.Value, max, chars int, re *regexp.Regexp) (map[string]string, bool) {
	if v == nil {
		return nil, true
	}
	if v.Kind != strictjson.Object || len(v.Members) > max {
		return nil, false
	}
	out := make(map[string]string, len(v.Members))
	for _, m := range v.Members {
		if !re.MatchString(m.Name) || m.Value.Kind != strictjson.String || !Plain(m.Value.Str, chars) {
			return nil, false
		}
		out[m.Name] = m.Value.Str
	}
	return out, true
}

// members are the members of each element besides "type", and the required
// ones.
var elemMembers = map[string][2][]string{
	ElemText:         {{"text_key", "params", "data"}, nil},
	ElemStatus:       {{"tone", "label_key"}, {"tone", "label_key"}},
	ElemKeyValue:     {{"rows"}, {"rows"}},
	ElemTable:        {{"columns", "table_rows", "cursor"}, {"columns"}},
	ElemMeter:        {{"value", "label_key", "level", "value_text"}, {"value", "label_key", "level", "value_text"}},
	ElemNotice:       {{"tone", "text_key", "params"}, {"tone", "text_key"}},
	ElemEmpty:        {{"title_key", "description_key", "button"}, {"title_key"}},
	ElemGroup:        {{"title_key", "children"}, {"title_key", "children"}},
	ElemAction:       {{"action", "label_key", "args", "tone", "confirm_key"}, {"action", "label_key", "tone"}},
	ElemForm:         {{"action", "submit_key", "fields"}, {"action", "submit_key", "fields"}},
	ElemPlan:         {{"lines"}, {"lines"}},
	ElemProgress:     {{"operation", "phase_key"}, {"operation", "phase_key"}},
	ElemOutput:       {{"data", "cursor"}, {"data"}},
	ElemValueCopy:    {{"label_key", "copy"}, {"label_key", "copy"}},
	ElemLinkExternal: {{"label_key", "url"}, {"label_key", "url"}},
	ElemLinkInternal: {{"label_key", "page", "view"}, {"label_key"}},
}

func (d *decoder) element(v *strictjson.Value, depth int) (Elem, bool) {
	d.count++
	if d.count > Limits.ElementsPerAnswer || v.Kind != strictjson.Object {
		return Elem{}, false
	}
	var typ string
	for _, m := range v.Members {
		if m.Name == "type" && m.Value.Kind == strictjson.String {
			typ = m.Value.Str
		}
	}
	spec, known := elemMembers[typ]
	if !known || !slices.Contains(d.point.Elements, typ) {
		return Elem{}, false
	}
	names := append([]string{"type"}, spec[0]...)
	f, err := v.Fields("", names, append([]string{"type"}, spec[1]...))
	if err != nil {
		return Elem{}, false
	}
	el, _ := LookupElement(typ)
	lim := el.Limits
	e := Elem{Type: typ}
	ok := true
	switch typ {
	case ElemText:
		_, hasKey := f["text_key"]
		_, hasData := f["data"]
		if hasKey == hasData || (hasData && f["params"] != nil) {
			return Elem{}, false
		}
		if hasKey {
			e.TextKey, ok = d.key(f["text_key"])
			if ok {
				e.Params, ok = strMap(f["params"], MaxParams, MaxParamChars, reParam)
			}
		} else {
			e.Data, ok = str(f["data"], lim.MaxChars)
		}
	case ElemStatus:
		return d.status(f)
	case ElemKeyValue:
		e.Rows, ok = d.kvRows(f["rows"], lim)
	case ElemTable:
		ok = d.table(&e, f, lim)
	case ElemMeter:
		ok = d.meter(&e, f)
	case ElemNotice:
		if e.Tone, ok = closed(f["tone"], StatusTones); ok {
			if e.TextKey, ok = d.key(f["text_key"]); ok {
				if d.r.Sentences != nil && d.r.Sentences(e.TextKey) > lim.MaxSentences {
					return Elem{}, false
				}
				e.Params, ok = strMap(f["params"], MaxParams, MaxParamChars, reParam)
			}
		}
	case ElemEmpty:
		if e.TitleKey, ok = d.key(f["title_key"]); ok {
			if e.DescriptionKey, ok = d.optKey(f["description_key"]); ok && f["button"] != nil {
				// The optional one action of an empty state; allowed only where
				// the point allows actions.
				if !slices.Contains(d.point.Elements, ElemAction) {
					return Elem{}, false
				}
				var b Elem
				if b, ok = d.action(f["button"]); ok {
					e.Button = &b
				}
			}
		}
	case ElemGroup:
		ok = d.group(&e, f, depth, lim)
	case ElemAction:
		return d.actionFields(f)
	case ElemForm:
		ok = d.form(&e, f, lim)
	case ElemPlan:
		ok = d.plan(&e, f, lim)
	case ElemProgress:
		e.Operation, ok = str(f["operation"], 16)
		if ok && !reCID.MatchString(e.Operation) {
			ok = false
		}
		if ok {
			e.PhaseKey, ok = d.key(f["phase_key"])
		}
	case ElemOutput:
		ok = d.output(&e, f, lim)
	case ElemValueCopy:
		if e.LabelKey, ok = d.key(f["label_key"]); ok {
			e.Copy, ok = str(f["copy"], lim.MaxChars)
			ok = ok && e.Copy != ""
		}
	case ElemLinkExternal:
		if e.LabelKey, ok = d.key(f["label_key"]); ok {
			e.URL, ok = d.externalURL(f["url"])
		}
	case ElemLinkInternal:
		var l Elem
		l, ok = d.linkFields(f)
		e = l
	}
	if !ok {
		return Elem{}, false
	}
	return e, true
}

func (d *decoder) status(f map[string]*strictjson.Value) (Elem, bool) {
	e := Elem{Type: ElemStatus}
	var ok bool
	if e.Tone, ok = closed(f["tone"], StatusTones); !ok {
		return Elem{}, false
	}
	if e.LabelKey, ok = d.key(f["label_key"]); !ok {
		return Elem{}, false
	}
	return e, true
}

func (d *decoder) kvRows(v *strictjson.Value, lim ElementLimits) ([]KVRow, bool) {
	max := lim.MaxRows
	if d.point.ID == PointDashboardCard {
		max = CardKeyValueRows
	}
	items, err := v.List("", max)
	if err != nil || len(items) == 0 {
		return nil, false
	}
	rows := make([]KVRow, 0, len(items))
	for _, it := range items {
		f, err := it.Fields("", []string{"label_key", "value", "value_key", "note_key", "mono"}, []string{"label_key"})
		if err != nil {
			return nil, false
		}
		var r KVRow
		var ok bool
		if r.LabelKey, ok = d.key(f["label_key"]); !ok {
			return nil, false
		}
		_, hasV := f["value"]
		_, hasK := f["value_key"]
		if hasV == hasK {
			return nil, false
		}
		if hasV {
			if r.Value, ok = str(f["value"], lim.MaxValueChars); !ok {
				return nil, false
			}
		} else if r.ValueKey, ok = d.key(f["value_key"]); !ok {
			return nil, false
		}
		if r.NoteKey, ok = d.optKey(f["note_key"]); !ok {
			return nil, false
		}
		if mv := f["mono"]; mv != nil {
			if r.Mono, err = mv.Flag(""); err != nil {
				return nil, false
			}
		}
		rows = append(rows, r)
	}
	return rows, true
}

func (d *decoder) table(e *Elem, f map[string]*strictjson.Value, lim ElementLimits) bool {
	cols, err := f["columns"].List("", lim.MaxColumns)
	if err != nil || len(cols) == 0 {
		return false
	}
	for _, c := range cols {
		k, ok := d.key(c)
		if !ok {
			return false
		}
		e.Columns = append(e.Columns, k)
	}
	var rows []*strictjson.Value
	if rv := f["table_rows"]; rv != nil { // no rows: the member may be left out
		if rows, err = rv.List("", lim.MaxRows); err != nil {
			return false
		}
	}
	e.TableRows = []TableRow{}
	for _, rv := range rows {
		rf, err := rv.Fields("", []string{"cells", "link", "actions"}, []string{"cells"})
		if err != nil {
			return false
		}
		cells, err := rf["cells"].List("", len(e.Columns))
		if err != nil || len(cells) != len(e.Columns) {
			return false
		}
		var row TableRow
		for _, cv := range cells {
			cf, err := cv.Fields("", []string{"data", "key", "status"}, nil)
			if err != nil || len(cf) != 1 {
				return false
			}
			var c Cell
			var ok bool
			switch {
			case cf["data"] != nil:
				c.Data, ok = str(cf["data"], lim.MaxValueChars)
			case cf["key"] != nil:
				c.Key, ok = d.key(cf["key"])
			default:
				var s Elem
				sf, err := cf["status"].Fields("", []string{"tone", "label_key"}, []string{"tone", "label_key"})
				if err != nil {
					return false
				}
				if s, ok = d.status(sf); ok {
					c.Status = &s
				}
			}
			if !ok {
				return false
			}
			row.Cells = append(row.Cells, c)
		}
		if lv := rf["link"]; lv != nil {
			lf, err := lv.Fields("", []string{"type", "label_key", "page", "view"}, []string{"type", "label_key"})
			if err != nil || lf["type"].Kind != strictjson.String || lf["type"].Str != ElemLinkInternal {
				return false
			}
			l, ok := d.linkFields(lf)
			if !ok {
				return false
			}
			row.Link = &l
		}
		if av := rf["actions"]; av != nil {
			acts, err := av.List("", MaxTableActions)
			if err != nil || !slices.Contains(d.point.Elements, ElemAction) {
				return false
			}
			for _, a := range acts {
				ae, ok := d.action(a)
				if !ok {
					return false
				}
				row.Actions = append(row.Actions, ae)
			}
		}
		e.TableRows = append(e.TableRows, row)
	}
	if cv := f["cursor"]; cv != nil {
		var ok bool
		if e.Cursor, ok = str(cv, MaxCursorChars); !ok || e.Cursor == "" {
			return false
		}
	}
	return true
}

func (d *decoder) meter(e *Elem, f map[string]*strictjson.Value) bool {
	v := f["value"]
	if v.Kind != strictjson.Number {
		return false
	}
	var x float64
	if json.Unmarshal([]byte(v.Num), &x) != nil || x < 0 || x > 1 {
		return false
	}
	e.Value = &x
	var ok bool
	if e.LabelKey, ok = d.key(f["label_key"]); !ok {
		return false
	}
	if e.Level, ok = closed(f["level"], MeterLevels); !ok {
		return false
	}
	e.ValueText, ok = str(f["value_text"], MaxMeterText)
	return ok && e.ValueText != ""
}

func (d *decoder) group(e *Elem, f map[string]*strictjson.Value, depth int, lim ElementLimits) bool {
	var ok bool
	if e.TitleKey, ok = d.key(f["title_key"]); !ok || depth > lim.MaxDepth {
		return false
	}
	kids, err := f["children"].List("", lim.MaxChildren)
	if err != nil || len(kids) == 0 {
		return false
	}
	for _, k := range kids {
		c, ok := d.element(k, depth+1)
		if !ok {
			return false
		}
		e.Children = append(e.Children, c)
	}
	return true
}

// action decodes a whole action element (with its member type).
func (d *decoder) action(v *strictjson.Value) (Elem, bool) {
	spec := elemMembers[ElemAction]
	f, err := v.Fields("", append([]string{"type"}, spec[0]...), append([]string{"type"}, spec[1]...))
	if err != nil || f["type"].Kind != strictjson.String || f["type"].Str != ElemAction {
		return Elem{}, false
	}
	d.count++
	return d.actionFields(f)
}

func (d *decoder) actionFields(f map[string]*strictjson.Value) (Elem, bool) {
	e := Elem{Type: ElemAction}
	var ok bool
	if e.Action, ok = nameOf(f["action"]); !ok {
		return Elem{}, false
	}
	if e.LabelKey, ok = d.key(f["label_key"]); !ok {
		return Elem{}, false
	}
	if e.Tone, ok = closed(f["tone"], ActionTones); !ok {
		return Elem{}, false
	}
	if e.Args, ok = strMap(f["args"], MaxArgs, MaxArgChars, reName); !ok {
		return Elem{}, false
	}
	if e.ConfirmKey, ok = d.optKey(f["confirm_key"]); !ok {
		return Elem{}, false
	}
	return e, true
}

func (d *decoder) linkFields(f map[string]*strictjson.Value) (Elem, bool) {
	d.links++
	e := Elem{Type: ElemLinkInternal}
	var ok bool
	if e.LabelKey, ok = d.key(f["label_key"]); !ok {
		return Elem{}, false
	}
	pv, vv := f["page"], f["view"]
	if (pv == nil) == (vv == nil) {
		return Elem{}, false
	}
	if pv != nil {
		e.Page, ok = closed(pv, CorePages)
	} else {
		e.View, ok = nameOf(vv) // always a view of the same plugin: the core builds the address
	}
	return e, ok
}

func (d *decoder) form(e *Elem, f map[string]*strictjson.Value, lim ElementLimits) bool {
	var ok bool
	if e.Action, ok = nameOf(f["action"]); !ok {
		return false
	}
	if e.SubmitKey, ok = d.key(f["submit_key"]); !ok {
		return false
	}
	fields, err := f["fields"].List("", lim.MaxFields)
	if err != nil || len(fields) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, fv := range fields {
		ff, err := fv.Fields("", []string{"name", "kind", "label_key", "help_key", "value", "options", "required", "max_length", "min", "max", "pattern_id"}, []string{"name", "kind", "label_key"})
		if err != nil {
			return false
		}
		var x FormField
		if x.Name, ok = nameOf(ff["name"]); !ok || seen[x.Name] {
			return false
		}
		seen[x.Name] = true
		if x.Kind, ok = closed(ff["kind"], FieldKinds); !ok {
			return false
		}
		if x.LabelKey, ok = d.key(ff["label_key"]); !ok {
			return false
		}
		if x.HelpKey, ok = d.optKey(ff["help_key"]); !ok {
			return false
		}
		if x.Value, ok = optStr(ff["value"], MaxFieldChars); !ok || (x.Kind == "secret" && ff["value"] != nil) {
			return false
		}
		if ov := ff["options"]; ov != nil {
			opts, err := ov.List("", MaxSelectOptions)
			if err != nil || x.Kind != "select" || len(opts) == 0 {
				return false
			}
			for _, o := range opts {
				of, err := o.Fields("", []string{"value", "label_key"}, []string{"value", "label_key"})
				if err != nil {
					return false
				}
				var op FormOption
				if op.Value, ok = str(of["value"], MaxNameChars); !ok || op.Value == "" {
					return false
				}
				if op.LabelKey, ok = d.key(of["label_key"]); !ok {
					return false
				}
				x.Options = append(x.Options, op)
			}
		} else if x.Kind == "select" {
			return false
		}
		if rv := ff["required"]; rv != nil {
			if x.Required, err = rv.Flag(""); err != nil {
				return false
			}
		}
		if mv := ff["max_length"]; mv != nil {
			n, err := mv.Int("", 1, MaxFieldChars)
			if err != nil || (x.Kind != "text" && x.Kind != "secret") {
				return false
			}
			x.MaxLength = int(n)
		}
		for _, b := range []struct {
			k   string
			dst **int64
		}{{"min", &x.Min}, {"max", &x.Max}} {
			if bv := ff[b.k]; bv != nil {
				n, err := bv.Int("", -(1 << 53), 1<<53)
				if err != nil || x.Kind != "number" {
					return false
				}
				*b.dst = &n
			}
		}
		if x.Min != nil && x.Max != nil && *x.Min > *x.Max {
			return false
		}
		if pv := ff["pattern_id"]; pv != nil {
			p, err := pv.Text("")
			if _, known := Patterns[p]; err != nil || !known || x.Kind != "text" {
				return false
			}
			x.PatternID = p
		}
		e.Fields = append(e.Fields, x)
	}
	return true
}

func (d *decoder) plan(e *Elem, f map[string]*strictjson.Value, lim ElementLimits) bool {
	lines, err := f["lines"].List("", lim.MaxLines)
	if err != nil || len(lines) == 0 {
		return false
	}
	for _, lv := range lines {
		lf, err := lv.Fields("", []string{"kind", "text_key", "data"}, []string{"kind", "text_key", "data"})
		if err != nil {
			return false
		}
		var l PlanLine
		var ok bool
		if l.Kind, ok = closed(lf["kind"], PlanKinds); !ok {
			return false
		}
		if l.TextKey, ok = d.key(lf["text_key"]); !ok {
			return false
		}
		if l.Data, ok = str(lf["data"], 200); !ok {
			return false
		}
		e.Lines = append(e.Lines, l)
	}
	return true
}

// output keeps line feeds and tabs, removes every other control character
// (contract C-4: "removes control characters before it shows a line") and
// masks secrets; the bounds hold for what the plugin sent.
func (d *decoder) output(e *Elem, f map[string]*strictjson.Value, lim ElementLimits) bool {
	v := f["data"]
	if v.Kind != strictjson.String || len(v.Str) > lim.MaxBytes || !utf8.ValidString(v.Str) {
		return false
	}
	if strings.Count(v.Str, "\n")+1 > lim.MaxLines {
		return false
	}
	e.Data = MaskSecrets(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, v.Str))
	if cv := f["cursor"]; cv != nil {
		var ok bool
		if e.Cursor, ok = str(cv, MaxCursorChars); !ok || e.Cursor == "" {
			return false
		}
	}
	return true
}

// reSecret finds a value after a word that names a secret (ORB-LOG-002).
var reSecret = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api[_-]?key|authkey|auth[_-]?key|private[_-]?key)(\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s"',;]+)`)

// MaskSecrets replaces the value after a word that names a secret with
// "********".
func MaskSecrets(s string) string {
	return reSecret.ReplaceAllString(s, "${1}${2}********")
}

func (d *decoder) externalURL(v *strictjson.Value) (string, bool) {
	s, ok := str(v, MaxURLChars)
	if !ok {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Port() != "" || u.Opaque != "" {
		return "", false
	}
	if !slices.Contains(d.r.LinkHosts, strings.ToLower(u.Hostname())) {
		return "", false
	}
	return u.String(), true
}

// Sentences counts the sentences of a text: the ends ".", "?" and "!"
// followed by a space or the end.
func Sentences(s string) int {
	n := 0
	rs := []rune(strings.TrimSpace(s))
	for i, r := range rs {
		if (r == '.' || r == '?' || r == '!') && (i == len(rs)-1 || rs[i+1] == ' ') {
			n++
		}
	}
	if n == 0 && len(rs) > 0 {
		n = 1
	}
	return n
}
