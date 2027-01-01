// Apps of more than one container (ADR 0019 A11 and A25). The further
// containers are data of this program, never of the app list: a list can only
// ask for one of these sets. The first part holds the network all containers of
// the app share, so they reach each other on 127.0.0.1 and nothing but the
// app's port is published.

package main

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/applist"
)

// partTemplate is a further container of a template.
type partTemplate struct {
	name     string // the container is oarfish-<template>-<name>
	image    string
	memoryMB int
	port     int // published on the same number, for the browser; 0 for none
	folder   appMount
	// root runs it as root of its user namespace, the engine's user. PostgreSQL
	// refuses that and takes a user of its own for its folder.
	root bool
	// env are the lines of its environment file, from the app's keys.
	env func(appKeys) []string
	// more are further fixed options of "podman run", args its command.
	more []string
	args []string
}

const (
	valkeyImage = "docker.io/valkey/valkey@sha256:63acba13b60aa26caba528dd1db935fc635607daf043cd49f76162187059784c"

	immichUser = "postgres"
	affineUser = "affine"
)

func valkeyPart() partTemplate {
	return partTemplate{name: "redis", image: valkeyImage, memoryMB: 128, folder: appMount{"redis", "/data"}, root: true}
}

// postgresPart is the database of an app; only the app's containers reach it.
func postgresPart(image, user, database string) partTemplate {
	return partTemplate{name: "db", image: image, memoryMB: 1024, folder: appMount{"db", "/var/lib/postgresql/data"},
		env: func(k appKeys) []string {
			return []string{"POSTGRES_PASSWORD=" + k.secret, "POSTGRES_USER=" + user, "POSTGRES_DB=" + database,
				"POSTGRES_INITDB_ARGS=--data-checksums"}
		},
		more: []string{"--shm-size", "128m"}}
}

// partsByFeature are the further containers, by the requirement of an entry.
var partsByFeature = map[string][]partTemplate{
	applist.FeatureSafebucket: {{name: "store", image: "docker.io/rustfs/rustfs@sha256:1803faef57627e2d9c2e7d89d655d712ddded5389040054987163043fecb6a3c",
		memoryMB: 384, port: 9000, folder: appMount{"store", "/data"}, root: true}},
	applist.FeaturePaperless: {valkeyPart()},
	applist.FeatureLibreChat: {{name: "db", image: "docker.io/library/mongo@sha256:409c6c0c62512e19f2b24460e17d5114ed147d555ef4b782d72c902cb816c81c",
		memoryMB: 512, folder: appMount{"db", "/data/db"}, root: true,
		args: []string{"mongod", "--noauth", "--bind_ip", "127.0.0.1"}}},
	applist.FeatureImmich: {valkeyPart(), postgresPart("docker.io/tensorchord/vchord-postgres@sha256:b2ed27f2a0a42fe7fde51581e57e57c9270e037834693e898234078e0a94b417", immichUser, "immich")},
	applist.FeatureAFFiNE: {valkeyPart(), postgresPart("docker.io/pgvector/pgvector@sha256:e6d8e5e37ceb25639628e11ca011b90ff6f2b7beb9c2698b2575f3b0038a4c30", affineUser, "affine")},
}

// appEnvByFeature are the secret lines of the app's environment file. The keys
// stay as long as the data does.
var appEnvByFeature = map[string]func(appKeys) []string{
	applist.FeatureAFFiNE: func(k appKeys) []string {
		return []string{"DATABASE_URL=postgresql://" + affineUser + ":" + k.secret + "@127.0.0.1:5432/affine"}
	},
	applist.FeaturePaperless: func(k appKeys) []string {
		return []string{"PAPERLESS_SECRET_KEY=" + k.token}
	},
	applist.FeatureLibreChat: func(k appKeys) []string {
		return []string{"JWT_SECRET=" + k.token, "JWT_REFRESH_SECRET=" + k.secret + k.access,
			"CREDS_KEY=" + k.token, "CREDS_IV=" + k.mfa}
	},
	applist.FeatureImmich: func(k appKeys) []string {
		return []string{"DB_PASSWORD=" + k.secret, "DB_USERNAME=" + immichUser, "DB_DATABASE_NAME=immich"}
	},
}

// envFiles writes the environment files of an app and its parts.
func (h packageHost) envFiles(c deployChoice, on deployHost, folder string) error {
	t := containerTemplates[c.Template]
	k, err := h.keys(folder, on.uid, on.gid)
	if err != nil {
		return err
	}
	if c.Template == "affine" && h.affineConfig(folder, on.uid, on.gid) != nil {
		return errors.New("the settings cannot be written")
	}
	files := map[string]string{}
	for _, p := range t.parts {
		if p.env != nil {
			files[p.name] = strings.Join(p.env(k), "\n") + "\n"
		}
	}
	if c.Template == "safebucket" {
		files["store"] = storeEnv(k)
		files["app"] = safebucketEnv(c, k)
		if err := h.privateFile(folder+"/curl.conf", curlConfig(k), on.uid, on.gid); err != nil {
			return err
		}
	} else {
		var lines []string
		if t.secrets != nil {
			lines = t.secrets(k)
		}
		if t.passwordEnv != "" {
			lines = append(lines, t.accountLines(c))
		}
		files["app"] = strings.Join(lines, "\n") + "\n"
	}
	for name, text := range files {
		if err := h.privateFile(folder+"/"+name+".env", text, on.uid, on.gid); err != nil {
			return err
		}
	}
	return nil
}

// deployWithParts starts the parts and then the app of a template that has
// some. LibreChat's setup token labels every container of this attempt, so
// cleanup can establish ownership even after an ambiguous run outcome.
func (h packageHost) deployWithParts(ctx context.Context, c deployChoice, on deployHost, folder string) string {
	t := containerTemplates[c.Template]
	if h.envFiles(c, on, folder) != nil {
		return refusalFolder
	}
	for i, p := range t.parts {
		name := "oarfish-" + c.Template + "-" + p.name
		if _, code, err := h.run(ctx, podmanTool, partArgs(c, folder, i)); err != nil || code != 0 {
			return h.undoParts(ctx, c.Template, refusalEngineFailed, c.setupToken)
		}
		if c.Template == "safebucket" {
			if h.makeBucket(ctx, name, "http://"+c.Host+":"+strconv.Itoa(c.Port)) != nil {
				return h.undoParts(ctx, c.Template, refusalStore, c.setupToken)
			}
		}
	}
	if _, code, err := h.run(ctx, podmanTool, deployArgs(c, folder, "")); err != nil || code != 0 {
		return h.undoParts(ctx, c.Template, refusalEngineFailed, c.setupToken)
	}
	return refusalNone
}

// undoParts uses the verified, cancellation-safe cleanup for LibreChat and the
// existing cleanup for the other apps.
func (h packageHost) undoParts(ctx context.Context, template, refusal, setupToken string) string {
	if template == "librechat" {
		return h.undoLibreChat(ctx, refusal, setupToken)
	}
	return h.undo(ctx, template, refusal)
}

// undo removes what a failed setup started; the folders stay.
func (h packageHost) undo(ctx context.Context, template, refusal string) string {
	for _, name := range containerNames(template) {
		h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", name})
	}
	return refusal
}

// partArgs is the fixed vector of "podman run" for the i-th part. The first one
// publishes the app's port as well, since the app uses its network.
func partArgs(c deployChoice, folder string, i int) []string {
	t := containerTemplates[c.Template]
	p := t.parts[i]
	args := []string{"run", "--detach",
		"--name", "oarfish-" + c.Template + "-" + p.name,
		"--label", partLabel + "=" + c.Template,
		"--restart", "always"}
	if i == 0 {
		args = append(args, "--publish", strconv.Itoa(c.Port)+":"+strconv.Itoa(t.port))
	} else {
		args = append(args, "--network", "container:oarfish-"+c.Template+"-"+t.parts[0].name)
	}
	if p.port != 0 {
		args = append(args, "--publish", strconv.Itoa(p.port)+":"+strconv.Itoa(p.port))
	}
	args = append(args,
		"--memory", strconv.Itoa(p.memoryMB)+"m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size="+strconv.Itoa(c.LogMB)+"mb")
	if c.setupToken != "" {
		args = append(args, "--label", librechatSetupLabel+"="+c.setupToken)
	}
	args = append(args, p.more...)
	if p.root {
		args = append(args, "--user", "0:0")
	}
	if p.env != nil || c.Template == "safebucket" {
		args = append(args, "--env-file", folder+"/"+p.name+".env")
	}
	args = append(args, "--volume", folder+"/"+p.folder.sub+":"+p.folder.inside)
	if c.Template == "safebucket" {
		args = append(args, "--volume", folder+"/curl.conf:/run/curl.conf:ro")
	}
	return append(append(args, p.image), p.args...)
}
