package main

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
)

// decodeSettings takes exactly the members of a change of settings.
func decodeSettings(raw []byte) (*appsettings.Settings, bool) {
	if _, err := strictMembers(raw, []string{"port", "memory", "log_mb", "env", "host", "folders"}); err != nil {
		return nil, false
	}
	var s appsettings.Settings
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return &s, s.Valid()
}
