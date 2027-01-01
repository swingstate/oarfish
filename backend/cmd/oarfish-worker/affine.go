// AFFiNE (ADR 0019 A29): the migration before every start, the settings that
// close the registration and the first account.

package main

import (
	"context"
	"errors"
	"os"
)

const (
	// affineStart migrates the database of the image it runs in, then serves. It
	// is the command of the app, so setting up, updating and going back all
	// migrate, as upstream's separate migration container does.
	affineStart = "node ./scripts/self-host-predeploy.js && exec node ./dist/main.js"
	// affinePasswordMax is the longest password AFFiNE takes by default.
	affinePasswordMax = 32
	// affineSettings close the public registration. The indexer is the one of
	// upstream's own example.
	affineSettings = `{"deployment":{"type":"selfhosted"},"auth":{"allowSignup":false,"allowSignupForOauth":false},"indexer":{"enabled":true,"provider.type":"embedded"}}
`
	// affineCreate asks the app itself for the first account. It answers 403
	// when there is one already, as with kept data. The password is read from
	// standard input.
	affineCreate = `let p="";process.stdin.on("data",d=>p+=d).on("end",async()=>{const [email,name]=process.argv.slice(1);const r=await fetch("http://127.0.0.1:3010/api/setup/create-admin-user",{method:"POST",headers:{"content-type":"application/json"},body:JSON.stringify({email,name,password:p.replace(/\n$/,"")})});process.exit(r.ok||r.status===403?0:1)})`
)

// affineConfig writes the settings where there are none; what is there stays.
func (h packageHost) affineConfig(folder string, uid, gid int) error {
	name := folder + "/config/config.json"
	if _, err := os.Lstat(h.path(name)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return h.privateFile(name, affineSettings, uid, gid)
}

// provisionAFFiNE waits for the app and creates the first account.
func (h packageHost) provisionAFFiNE(ctx context.Context, c deployChoice) string {
	if h.talk == nil || !h.healthy(ctx, c.Port, containerTemplates[c.Template].health) {
		return refusalEngineFailed
	}
	args := []string{"exec", "-i", "oarfish-affine", "node", "-e", affineCreate, "--", c.Email, c.User}
	_, _, code, err := h.talk(ctx, args, c.Password+"\n")
	if err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}
