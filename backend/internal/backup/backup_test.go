package backup

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

const testPassword = "korrekt-pferd-batterie"

var cheap = Params{MemoryKiB: 8 * 1024, Time: 1, Threads: 1}

func doc() Document {
	return Document{
		Created:  time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC),
		Hardware: "test-hardware",
		Release:  "v0.0.0-test",
		Sections: map[string]Section{SectionShares: {Schema: 1, Data: json.RawMessage(`[{"password":"unique-share-secret"}]`)}},
	}
}

func seal(t *testing.T) []byte {
	t.Helper()
	file, err := Seal(doc(), testPassword, cheap)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRoundTripHidesContent(t *testing.T) {
	file := seal(t)
	for _, clearText := range []string{"unique-share-secret", "test-hardware", testPassword} {
		if bytes.Contains(file, []byte(clearText)) {
			t.Fatalf("the file holds %q in clear", clearText)
		}
	}
	got, err := Open(file, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hardware != "test-hardware" || string(got.Sections[SectionShares].Data) != string(doc().Sections[SectionShares].Data) {
		t.Fatalf("content changed: %+v", got)
	}
	if bytes.Equal(file, seal(t)) {
		t.Fatal("two files of the same content are equal: salt or nonce is fixed")
	}
}

func TestOpenRefuses(t *testing.T) {
	good := seal(t)
	change := func(at int, b byte) []byte {
		f := bytes.Clone(good)
		f[at] = b
		return f
	}
	huge := bytes.Clone(good)
	binary.BigEndian.PutUint32(huge[len(magic)+1:], 4<<20) // 4 GiB
	for name, c := range map[string]struct {
		file []byte
		pw   string
		want error
	}{
		"wrong password":   {good, testPassword + "x", ErrPassword},
		"changed content":  {change(len(good)-1, good[len(good)-1]^1), testPassword, ErrPassword},
		"changed salt":     {change(len(magic)+10, good[len(magic)+10]^1), testPassword, ErrPassword},
		"cut off":          {good[:len(good)-1], testPassword, ErrPassword},
		"newer format":     {change(len(magic), format+1), testPassword, ErrNewer},
		"other file":       {[]byte("#!/bin/sh\necho no\n" + string(make([]byte, 80))), testPassword, ErrNotBackup},
		"empty":            {nil, testPassword, ErrNotBackup},
		"memory too large": {huge, testPassword, ErrNotBackup},
		"file too large":   {make([]byte, MaxSize+1), testPassword, ErrTooLarge},
	} {
		if _, err := Open(c.file, c.pw); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestSealRefuses(t *testing.T) {
	if _, err := Seal(doc(), "elf-zeichen", cheap); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("short password: %v", err)
	}
	if _, err := Seal(doc(), "            ", cheap); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("blank password: %v", err)
	}
	for name, c := range map[string]struct {
		section string
		s       Section
		want    error
	}{
		"newer schema":    {SectionShares, Section{Schema: 2, Data: json.RawMessage(`[]`)}, ErrNewer},
		"unknown section": {"packages", Section{Schema: 1, Data: json.RawMessage(`[]`)}, ErrNewer},
		"no data":         {SectionShares, Section{Schema: 1}, ErrDocument},
	} {
		d := doc()
		d.Sections = map[string]Section{c.section: c.s}
		if _, err := Seal(d, testPassword, cheap); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	big := doc()
	big.Sections = map[string]Section{SectionShares: {Schema: 1, Data: json.RawMessage(`"` + string(bytes.Repeat([]byte("a"), MaxSize)) + `"`)}}
	if _, err := Seal(big, testPassword, cheap); !errors.Is(err, ErrTooLarge) {
		t.Errorf("large document: %v", err)
	}
}

func TestDefaultParamsAreAccepted(t *testing.T) {
	if !DefaultParams.valid() {
		t.Fatal("the default parameters are outside the bounds of the reader")
	}
}
