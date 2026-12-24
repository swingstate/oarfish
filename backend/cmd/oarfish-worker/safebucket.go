// Safebucket (ADR 0019 A11) is the one template with a second container: its
// object store (RustFS). Both run with the files of the engine's user, share
// the store's network and are stepped and removed together. The browser talks
// to the store too, so both are set up for the address the person used.
package main

import (
	"context"
	"crypto/md5" // the S3 interface asks for Content-MD5 on a CORS rule
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// partTemplate is a second container a template needs.
type partTemplate struct {
	name     string // the container is oarfish-<template>-<name>
	image    string
	memoryMB int
	port     int // published on the same number, for the browser
	folder   appMount
}

const (
	partLabel  = "oarfish.part"
	storeBoot  = 90 * time.Second
	bucketName = "safebucket"

	refusalSmall = "hardware_too_small"
	refusalStore = "app_setup_failed"
)

var (
	reAppHost  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	reAppEmail = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$`)
	// Printable ASCII without the space, so that a line of an env file holds it.
	reAppPassword = regexp.MustCompile(`^[!-~]{12,72}$`)
)

// appKeys are the keys the two containers share and that must stay the same as
// long as the data stays.
type appKeys struct{ token, mfa, access, secret string }

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// keys reads the keys in the app's folder, or makes and writes them.
func (h packageHost) keys(folder string, uid, gid int) (appKeys, error) {
	path := h.path(folder + "/keys")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err == nil {
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, 512))
		v := strings.Fields(string(data))
		if err != nil || len(v) != 4 {
			return appKeys{}, errors.New("the keys cannot be read")
		}
		return appKeys{v[0], v[1], v[2], v[3]}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return appKeys{}, err
	}
	var v [4]string
	for i, n := range []int{32, 16, 12, 24} { // the MFA key is 32 characters
		if v[i], err = randomHex(n); err != nil {
			return appKeys{}, err
		}
	}
	return appKeys{v[0], v[1], v[2], v[3]}, h.privateFile(folder+"/keys", strings.Join(v[:], "\n")+"\n", uid, gid)
}

// privateFile writes a new file only the engine's user reads. What was there is
// removed first; nothing is followed.
func (h packageHost) privateFile(name, text string, uid, gid int) error {
	path := h.path(name)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		return err
	}
	// Chmod needs the owner; the mode of the open call is already 0600.
	return f.Chown(uid, gid)
}

func storeEnv(k appKeys) string {
	return "RUSTFS_ACCESS_KEY=" + k.access + "\nRUSTFS_SECRET_KEY=" + k.secret + "\n"
}

func safebucketEnv(c deployChoice, k appKeys) string {
	web := "http://" + c.Host + ":" + strconv.Itoa(c.Port)
	lines := []string{
		"APP__PROFILE=default", "APP__API_URL=" + web, "APP__WEB_URL=" + web, "APP__PORT=8080",
		"APP__TOKEN_SECRET=" + k.token, "APP__MFA_ENCRYPTION_KEY=" + k.mfa, "APP__MFA_REQUIRED=false",
		"APP__ADMIN_EMAIL=" + c.Email, "APP__ADMIN_PASSWORD=" + c.Password,
		"APP__ALLOWED_ORIGINS=" + web, "APP__TRUSTED_PROXIES=127.0.0.1/32",
		"APP__TRASH_RETENTION_DAYS=7", "APP__STATIC_FILES__ENABLED=true", "APP__MAX_UPLOAD_SIZE=5368709120",
		"STORAGE__TYPE=rustfs", "STORAGE__RUSTFS__BUCKET_NAME=" + bucketName,
		"STORAGE__RUSTFS__ENDPOINT=127.0.0.1:9000", "STORAGE__RUSTFS__EXTERNAL_ENDPOINT=http://" + c.Host + ":9000",
		"STORAGE__RUSTFS__ACCESS_KEY=" + k.access, "STORAGE__RUSTFS__SECRET_KEY=" + k.secret,
		"DATABASE__TYPE=sqlite", "DATABASE__SQLITE__PATH=/app/data/safebucket.db",
		"CACHE__TYPE=memory", "EVENTS__TYPE=memory",
		"EVENTS__QUEUES__NOTIFICATIONS__NAME=safebucket-notifications",
		"EVENTS__QUEUES__BUCKET_EVENTS__NAME=safebucket-bucket-events",
		"EVENTS__QUEUES__OBJECT_DELETION__NAME=safebucket-object-deletion",
		"NOTIFIER__TYPE=filesystem", "NOTIFIER__FILESYSTEM__DIRECTORY=/app/data/notifications",
		"ACTIVITY__TYPE=filesystem", "ACTIVITY__FILESYSTEM__DIRECTORY=/app/data/activity",
		"AUTH__PROVIDERS__KEYS=local", "AUTH__PROVIDERS__LOCAL__NAME=local",
		"AUTH__PROVIDERS__LOCAL__TYPE=local", "AUTH__PROVIDERS__LOCAL__SHARING__ALLOWED=true",
		"GOGC=50",
	}
	return strings.Join(lines, "\n") + "\n"
}

// curlConfig signs the requests to the store. It is a file and not an argument,
// so that the keys are in no process list.
func curlConfig(k appKeys) string {
	return "user = \"" + k.access + ":" + k.secret + "\"\naws-sigv4 = \"aws:amz:us-east-1:s3\"\n"
}

// makeBucket creates the bucket and lets the app's page, and only it, reach the
// store from the browser. It runs the curl of the store's image inside the
// store: the worker itself does not speak to any network.
func (h packageHost) makeBucket(ctx context.Context, store, origin string) error {
	cors := "<CORSConfiguration><CORSRule><AllowedOrigin>" + origin + "</AllowedOrigin>" +
		"<AllowedMethod>GET</AllowedMethod><AllowedMethod>PUT</AllowedMethod><AllowedMethod>POST</AllowedMethod>" +
		"<AllowedMethod>DELETE</AllowedMethod><AllowedMethod>HEAD</AllowedMethod><AllowedHeader>*</AllowedHeader>" +
		"<ExposeHeader>ETag</ExposeHeader></CORSRule></CORSConfiguration>"
	sum := md5.Sum([]byte(cors))
	put := func(path string, more ...string) string {
		args := append([]string{"exec", store, "curl", "--silent", "--output", "/dev/null", "--write-out", "%{http_code}",
			"--max-time", "10", "--config", "/run/curl.conf", "--request", "PUT"}, more...)
		out, code, err := h.run(ctx, podmanTool, append(args, "http://127.0.0.1:9000/"+bucketName+path))
		if err != nil || code != 0 {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	ctx, cancel := context.WithTimeout(ctx, storeBoot)
	defer cancel()
	for {
		// 409: the bucket is there from before.
		if status := put(""); status == "200" || status == "409" {
			break
		}
		select {
		case <-ctx.Done():
			return errors.New("the store did not answer")
		case <-time.After(h.storePause()):
		}
	}
	if put("?cors=", "--header", "content-md5: "+base64.StdEncoding.EncodeToString(sum[:]), "--data-binary", cors) != "200" {
		return errors.New("the store took no rule")
	}
	return nil
}

func (h packageHost) storePause() time.Duration {
	if h.pause > 0 {
		return h.pause
	}
	return 2 * time.Second
}

// deployWithPart starts the part and then the app of a template that has one.
func (h packageHost) deployWithPart(ctx context.Context, c deployChoice, on deployHost, folder string) string {
	t := containerTemplates[c.Template]
	k, err := h.keys(folder, on.uid, on.gid)
	if err != nil {
		return refusalFolder
	}
	if h.privateFile(folder+"/store.env", storeEnv(k), on.uid, on.gid) != nil ||
		h.privateFile(folder+"/curl.conf", curlConfig(k), on.uid, on.gid) != nil ||
		h.privateFile(folder+"/app.env", safebucketEnv(c, k), on.uid, on.gid) != nil {
		return refusalFolder
	}
	for _, args := range [][]string{partArgs(c, folder), deployArgs(c, folder, "")} {
		if _, code, err := h.run(ctx, podmanTool, args); err != nil || code != 0 {
			return h.undo(ctx, c.Template, refusalEngineFailed)
		}
		if args[len(args)-1] == t.part.image {
			if h.makeBucket(ctx, "oarfish-"+c.Template+"-"+t.part.name, "http://"+c.Host+":"+strconv.Itoa(c.Port)) != nil {
				return h.undo(ctx, c.Template, refusalStore)
			}
		}
	}
	return refusalNone
}

// undo removes what a failed setup started; the folders stay.
func (h packageHost) undo(ctx context.Context, template, refusal string) string {
	name := "oarfish-" + template
	h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", name})
	h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", name + "-" + containerTemplates[template].part.name})
	return refusal
}

// partArgs is the fixed vector of "podman run" for the part. It publishes the
// app's port as well, since the app uses the part's network.
func partArgs(c deployChoice, folder string) []string {
	t := containerTemplates[c.Template]
	p := t.part
	return []string{"run", "--detach",
		"--name", "oarfish-" + c.Template + "-" + p.name,
		"--label", partLabel + "=" + c.Template,
		"--restart", "always",
		"--publish", strconv.Itoa(c.Port) + ":" + strconv.Itoa(t.port),
		"--publish", strconv.Itoa(p.port) + ":" + strconv.Itoa(p.port),
		"--memory", strconv.Itoa(p.memoryMB) + "m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(c.LogMB) + "mb",
		"--user", "0:0",
		"--env-file", folder + "/store.env",
		"--volume", folder + "/" + p.folder.sub + ":" + p.folder.inside,
		"--volume", folder + "/curl.conf:/run/curl.conf:ro",
		p.image}
}
