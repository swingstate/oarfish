package updater

import (
	"context"
	"os"
	"path/filepath"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/appstore"
)

// The app list of ADR 0023 A3 on the service side: the list and its signature
// come anonymously from the default branch and are put where the root side
// reads them. Nothing is verified here; the channel and the service are not
// trusted, and the worker of the class apps-list decides.

const appsRepoPath = "release/apps"

// FetchAppList downloads the app list and its signature into
// <cache>/update/apps/ (directory 0755, files 0644). An error: there is no
// download of both.
func (u *Updater) FetchAppList(ctx context.Context) error {
	if u.cfg.CacheDir == "" {
		return fail(CodeUnavailable)
	}
	u.appsMu.Lock()
	defer u.appsMu.Unlock()
	base := filepath.Join(u.cfg.CacheDir, "update")
	dir := filepath.Join(base, "apps")
	// Nothing of an earlier download stays, also when this one fails.
	if err := os.RemoveAll(dir); err != nil {
		return fail(CodeCacheError)
	}
	files := map[string][]byte{}
	for name, limit := range map[string]int64{appstore.ListName: applist.MaxFile, appstore.SigName: 4 << 10} {
		data, e := u.gh.fetchURL(ctx, u.gh.rawBase+"/"+u.gh.repo+"/"+defaultBranch+"/"+appsRepoPath+"/"+name, limit)
		if e != nil {
			return e
		}
		files[name] = data
	}
	for _, d := range []string{base, dir} {
		if err := os.Mkdir(d, 0o755); err != nil && !os.IsExist(err) {
			return fail(CodeCacheError)
		}
		if err := os.Chmod(d, 0o755); err != nil {
			return fail(CodeCacheError)
		}
	}
	for name, b := range files {
		p := filepath.Join(dir, name)
		if os.WriteFile(p, b, 0o644) != nil || os.Chmod(p, 0o644) != nil {
			return fail(CodeCacheError)
		}
	}
	return nil
}
