package sdk

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
)

// Element is one element of contract section 3 in its wire form (G8.3,
// D-C124 item 5). It is the type of the contract package: the SDK builds it,
// the core decodes and checks the same form with the same code.
type (
	Element    = contract.Elem
	Row        = contract.KVRow
	TableRow   = contract.TableRow
	Cell       = contract.Cell
	Field      = contract.FormField
	FormOption = contract.FormOption
	PlanLine   = contract.PlanLine
)

// Text is a paragraph from a key of the plugin's locale files.
func Text(key string) Element { return Element{Type: contract.ElemText, TextKey: key} }

// TextP is a paragraph from a key with named parameters, filled with data
// and escaped by the core.
func TextP(key string, params map[string]string) Element {
	return Element{Type: contract.ElemText, TextKey: key, Params: params}
}

// TextData is a paragraph of plain data.
func TextData(s string) Element { return Element{Type: contract.ElemText, Data: s} }

// Status is a badge with a tone of the closed set and a label key.
func Status(tone, labelKey string) Element {
	return Element{Type: contract.ElemStatus, Tone: tone, LabelKey: labelKey}
}

// KeyValue is a list of rows.
func KeyValue(rows ...Row) Element { return Element{Type: contract.ElemKeyValue, Rows: rows} }

// Table is a table with column label keys and rows.
func Table(columns []string, rows ...TableRow) Element {
	if rows == nil {
		rows = []TableRow{}
	}
	return Element{Type: contract.ElemTable, Columns: columns, TableRows: rows}
}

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

// Action is a button that runs an action of the plugin. tone is default or
// critical; the level of the confirmation is the catalogue's, never the
// plugin's.
func Action(name, labelKey, tone string, args map[string]string) Element {
	return Element{Type: contract.ElemAction, Action: name, LabelKey: labelKey, Tone: tone, Args: args}
}

// Form is a set of fields with one submit button that runs an action.
func Form(action, submitKey string, fields ...Field) Element {
	return Element{Type: contract.ElemForm, Action: action, SubmitKey: submitKey, Fields: fields}
}

// Plan is the change preview of specification 5.2, step 4.
func Plan(lines ...PlanLine) Element { return Element{Type: contract.ElemPlan, Lines: lines} }

// Progress binds a progress bar to a broker operation's correlation ID.
func Progress(operation, phaseKey string) Element {
	return Element{Type: contract.ElemProgress, Operation: operation, PhaseKey: phaseKey}
}

// Output is bounded monospace text.
func Output(data string) Element { return Element{Type: contract.ElemOutput, Data: data} }

// ValueCopy is a short value with a copy button.
func ValueCopy(labelKey, value string) Element {
	return Element{Type: contract.ElemValueCopy, LabelKey: labelKey, Copy: value}
}

// LinkExternal is a link that leaves Oarfish, through the core's dialog.
func LinkExternal(labelKey, url string) Element {
	return Element{Type: contract.ElemLinkExternal, LabelKey: labelKey, URL: url}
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

// Validate checks the elements of one answer at an extension point with the
// core's own decoder (contract.DecodeAnswer): the element is known and
// allowed at the point, its keys are the plugin's, its data is plain text
// within its limits, and the answer is within the counts and sizes of table
// C-7. It does not cut anything. Whether a key exists in the locale files is
// checked by the core, which holds them.
func Validate(pluginID, point string, elems []Element) error {
	return validate(Plugin{ID: pluginID}, point, elems)
}

func validate(p Plugin, point string, elems []Element) error {
	if len(elems) == 0 {
		return ErrInvalidAnswer
	}
	b, err := json.Marshal(elems)
	if err != nil {
		return ErrInvalidAnswer
	}
	prefix := "plg." + p.ID + "."
	_, err = contract.DecodeAnswer(b, contract.AnswerRules{
		PluginID:  p.ID,
		Point:     point,
		HasKey:    func(k string) bool { return strings.HasPrefix(k, prefix) },
		LinkHosts: p.LinkHosts,
	})
	if err != nil {
		return ErrInvalidAnswer
	}
	return nil
}

// plain: bounded plain text without control characters.
func plain(s string, max int) bool { return contract.Plain(s, max) }
