// apps.list_accept (ADR 0023 A2) and the app templates in use. The downloaded
// files are not trusted: they are read within bounds, without following a link,
// and count only when the signature verifies with a key of the scope apps of
// the key list the update helper stored.

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/appstore"
	"github.com/swingstate/oarfish/backend/internal/keystore"
	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

const (
	opAppsListAccept = "apps.list_accept"
	classAppsList    = "apps-list"

	// appDownloads is where the service puts what it downloaded.
	appDownloads = "/var/cache/oarfish/update/apps"
	appsDir      = "apps"
)

// The refusals of an accept, beside refusalHostUnknown.
const (
	refusalAppListMissing   = "app_list_missing"
	refusalAppListInvalid   = "app_list_invalid"
	refusalAppListSignature = "app_list_signature"
	refusalAppListOld       = "app_list_old"
	refusalAppListConflict  = "app_list_conflict"
)

// appListHost are the places of the app list; only tests use others.
type appListHost struct {
	downloads, store string
	keys             func() *relverify.KeyList
}

var appListFrom = func(dir string) appListHost {
	return appListHost{downloads: appDownloads, store: filepath.Join(dir, appsDir), keys: storedKeys}
}

// storedKeys is the key list in effect; nil when none verifies, and then no
// app list is accepted and only the carried one is used.
func storedKeys() *relverify.KeyList {
	roots, err := trustkey.EmbeddedRoots()
	if err != nil {
		return nil
	}
	var store *os.Root
	if r, err := os.OpenRoot(keystore.Dir); err == nil {
		defer r.Close()
		store = r
	}
	floor, byRoot, _ := trustkey.Floor()
	var sigs [][]byte
	for _, s := range byRoot {
		sigs = append(sigs, s)
	}
	return keystore.List(store, roots, floor, sigs)
}

func (h appListHost) accept() string {
	raw, err1 := downloaded(filepath.Join(h.downloads, appstore.ListName), applist.MaxFile)
	sig, err2 := downloaded(filepath.Join(h.downloads, appstore.SigName), 4<<10)
	if err1 != nil || err2 != nil {
		return refusalAppListMissing
	}
	floor := carriedList()
	store, err := os.OpenRoot(h.store)
	if err != nil {
		return refusalHostUnknown
	}
	defer store.Close()
	switch _, err := appstore.Accept(store, floor, raw, sig, h.keys()); {
	case err == nil:
		return refusalNone
	case errors.Is(err, appstore.ErrInvalid):
		return refusalAppListInvalid
	case errors.Is(err, appstore.ErrSignature):
		return refusalAppListSignature
	case errors.Is(err, appstore.ErrOld):
		return refusalAppListOld
	case errors.Is(err, appstore.ErrConflict):
		return refusalAppListConflict
	}
	return refusalHostUnknown
}

// templates are the templates of the list in use. An app that a newer list
// withdraws, or needs more than this program for, keeps the carried data, so
// that it can still be removed, and is not set up any more.
func (h appListHost) templates() map[string]containerTemplate {
	out := templatesOf(floorList())
	floor := carriedList()
	store, err := os.OpenRoot(h.store)
	if err != nil {
		return out
	}
	defer store.Close()
	cur, err := appstore.Load(store, floor, h.keys())
	if err != nil || !cur.Stored {
		return out
	}
	newer := templatesOf(cur.List)
	for _, a := range cur.List.Apps {
		t, ok := newer[a.ID]
		if !ok {
			t = out[a.ID]
			t.blocked = true
		}
		out[a.ID] = t
	}
	return out
}

// carriedList is the list this program carries; a variable for the tests.
var carriedList = applist.FloorBytes

// downloaded reads a regular file of at most limit bytes without following a
// link at its end.
func downloaded(path string, limit int) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, os.ErrInvalid
	}
	return b, nil
}
