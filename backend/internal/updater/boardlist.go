package updater

import (
	"context"

	"github.com/swingstate/oarfish/backend/internal/boardlist"
)

// FetchBoardList downloads the board profile list and its signature from the
// default branch (ADR 0026). Nothing is verified here.
func (u *Updater) FetchBoardList(ctx context.Context) (list, sig []byte, err error) {
	base := u.gh.rawBase + "/" + u.gh.repo + "/" + defaultBranch + "/release/boards/"
	list, e := u.gh.fetchURL(ctx, base+boardlist.ListName, boardlist.MaxList)
	if e != nil {
		return nil, nil, e
	}
	sig, e = u.gh.fetchURL(ctx, base+boardlist.SigName, boardlist.MaxSig)
	if e != nil {
		return nil, nil, e
	}
	return list, sig, nil
}
