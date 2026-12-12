package sdk

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
)

// Element is one element of contract section 3, in the wire form of the
// draft protocol. The SDK builds and checks the elements of this list:
// text, status, key_value, meter, notice, empty, group and link_internal. The
// other elements of table C-4 (table, action, form, plan, progress, output,
// value_copy, link_external) come with the renderer of G8.3, which fixes their
// wire form; until then Validate refuses them.
type Element struct {
	Type           string    `json:"type"`
	TextKey        string    `json:"text_key,omitempty"`
	Data           string    `json:"data,omitempty"`
	Tone           string    `json:"tone,omitempty"`
	LabelKey       string    `json:"label_key,omitempty"`
	TitleKey       string    `json:"title_key,omitempty"`
	DescriptionKey string    `json:"description_key,omitempty"`
	Rows           []Row     `json:"rows,omitempty"`
	Value          *float64  `json:"value,omitempty"`
	ValueText      string    `json:"value_text,omitempty"`
	Level          string    `json:"level,omitempty"`
	Page           string    `json:"page,omitempty"`
	View           string    `json:"view,omitempty"`
	Children       []Element `json:"children,omitempty"`
}

// Row is one row of a key_value element: a label key and a value that is
// plain data.
type Row struct {
	LabelKey string `json:"label_key"`
	Value    string `json:"value"`
	Mono     bool   `json:"mono,omitempty"`
}

// Text is a paragraph from a key of the plugin's locale files.
func Text(key string) Element { return Element{Type: contract.ElemText, TextKey: key} }

// TextData is a paragraph of plain data.
func TextData(s string) Element { return Element{Type: contract.ElemText, Data: s} }

// Status is a badge with a tone of the closed set and a label key.
func Status(tone, labelKey string) Element {
	return Element{Type: contract.ElemStatus, Tone: tone, LabelKey: labelKey}
}

// KeyValue is a list of rows.
func KeyValue(rows ...Row) Element { return Element{Type: contract.ElemKeyValue, Rows: rows} }

// Meter is one value from 0 to 1 with its text.
func Meter(value float64, labelKey, level, text string) Element {
	return Element{Type: contract.ElemMeter, Value: &value, LabelKey: labelKey, Level: level, ValueText: text}
}

// Notice is a hint with a tone and a text key.
func Notice(tone, textKey string) Element {
	return Element{Type: contract.ElemNotice, Tone: tone, TextKey: textKey}
}

// Empty is the empty or error state of a view.
func Empty(titleKey, descriptionKey string) Element {
	return Element{Type: contract.ElemEmpty, TitleKey: titleKey, DescriptionKey: descriptionKey}
}

// Group is a sub-heading with children.
func Group(titleKey string, children ...Element) Element {
	return Element{Type: contract.ElemGroup, TitleKey: titleKey, Children: children}
}

// LinkPage links a core page; LinkView links a view of the same plugin.
func LinkPage(labelKey, page string) Element {
	return Element{Type: contract.ElemLinkInternal, LabelKey: labelKey, Page: page}
}

// LinkView links a view of the same plugin.
func LinkView(labelKey, view string) Element {
	return Element{Type: contract.ElemLinkInternal, LabelKey: labelKey, View: view}
}

// ErrInvalidAnswer is the error of Validate; the answer is not sent (an
// answer that breaks a limit is invalid as a whole, contract section 6).
var ErrInvalidAnswer = errors.New("sdk: answer breaks the contract")

// supported is the subset of C-4 that the SDK builds today.
var supported = []string{
	contract.ElemText, contract.ElemStatus, contract.ElemKeyValue, contract.ElemMeter,
	contract.ElemNotice, contract.ElemEmpty, contract.ElemGroup, contract.ElemLinkInternal,
}

// Validate checks the elements of one answer at an extension point against
// the contract data: the element is known and allowed at the point, its keys
// are the plugin's, its data is plain text within its limits, and the answer
// has at most the element count of table C-7. It does not cut anything.
func Validate(pluginID, point string, elems []Element) error {
	p, ok := contract.LookupPoint(point)
	if !ok || len(p.Elements) == 0 {
		return ErrInvalidAnswer
	}
	v := validator{prefix: "plg." + pluginID + ".", point: p}
	for _, e := range elems {
		if !v.element(e, 1) {
			return ErrInvalidAnswer
		}
	}
	if v.count > contract.Limits.ElementsPerAnswer || len(elems) == 0 {
		return ErrInvalidAnswer
	}
	if point == contract.PointDashboardCard && v.links > contract.CardLinks {
		return ErrInvalidAnswer
	}
	return nil
}

type validator struct {
	prefix string
	point  contract.Point
	count  int
	links  int
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (v *validator) key(k string) bool {
	tail, ok := strings.CutPrefix(k, v.prefix)
	return ok && tail != "" && len(k) <= 96
}

func (v *validator) optKey(k string) bool { return k == "" || v.key(k) }

// plain: bounded plain text without control characters.
func plain(s string, max int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

func (v *validator) element(e Element, depth int) bool {
	v.count++
	if !has(supported, e.Type) || !has(v.point.Elements, e.Type) {
		return false
	}
	el, _ := contract.LookupElement(e.Type)
	lim := el.Limits
	// Fields that the type does not have must be empty.
	clean := func(allowed ...string) bool {
		set := map[string]bool{
			"text_key": e.TextKey != "", "data": e.Data != "", "tone": e.Tone != "", "label_key": e.LabelKey != "",
			"title_key": e.TitleKey != "", "description_key": e.DescriptionKey != "", "rows": len(e.Rows) > 0,
			"value": e.Value != nil, "value_text": e.ValueText != "", "level": e.Level != "", "page": e.Page != "",
			"view": e.View != "", "children": len(e.Children) > 0,
		}
		for _, a := range allowed {
			delete(set, a)
		}
		for _, used := range set {
			if used {
				return false
			}
		}
		return true
	}
	switch e.Type {
	case contract.ElemText:
		if !clean("text_key", "data") || (e.TextKey == "") == (e.Data == "") {
			return false
		}
		return (e.TextKey == "" || v.key(e.TextKey)) && plain(e.Data, lim.MaxChars)
	case contract.ElemStatus:
		return clean("tone", "label_key") && has(contract.StatusTones, e.Tone) && v.key(e.LabelKey)
	case contract.ElemKeyValue:
		max := lim.MaxRows
		if v.point.ID == contract.PointDashboardCard {
			max = contract.CardKeyValueRows
		}
		if !clean("rows") || len(e.Rows) == 0 || len(e.Rows) > max {
			return false
		}
		for _, r := range e.Rows {
			if !v.key(r.LabelKey) || !plain(r.Value, lim.MaxValueChars) {
				return false
			}
		}
		return true
	case contract.ElemMeter:
		return clean("value", "label_key", "level", "value_text") && e.Value != nil && *e.Value >= 0 && *e.Value <= 1 &&
			v.key(e.LabelKey) && has(contract.MeterLevels, e.Level) && e.ValueText != "" && plain(e.ValueText, 64)
	case contract.ElemNotice:
		return clean("tone", "text_key") && has(contract.StatusTones, e.Tone) && v.key(e.TextKey)
	case contract.ElemEmpty:
		return clean("title_key", "description_key") && v.key(e.TitleKey) && v.optKey(e.DescriptionKey)
	case contract.ElemGroup:
		if !clean("title_key", "children") || !v.key(e.TitleKey) || depth > lim.MaxDepth ||
			len(e.Children) == 0 || len(e.Children) > lim.MaxChildren {
			return false
		}
		for _, c := range e.Children {
			if !v.element(c, depth+1) {
				return false
			}
		}
		return true
	case contract.ElemLinkInternal:
		v.links++
		if !clean("label_key", "page", "view") || !v.key(e.LabelKey) || (e.Page == "") == (e.View == "") {
			return false
		}
		return plain(e.Page, 32) && plain(e.View, 32) && !strings.ContainsAny(e.Page+e.View, "/#?:")
	}
	return false
}
