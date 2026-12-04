package main

// The dry run's side of the set signature (docs/RELEASING.md, "Dry run"). A
// dry run verifies against a throwaway key list, which does not name the
// owner's component key, so scripts/sign-dry-run.sh replaces the signature of
// the set in its copy of the release with one by a throwaway component key.
// Nothing of the tag path calls these two subcommands.
//
//	bundlegen setline -dir DIR              print the line to sign
//	bundlegen resign  -dir DIR -set-sig F   rewrite bundle and manifest with F

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// readBundle returns the manifest of DIR and the input that buildBundle needs
// to write exactly that manifest and bundle again. It fails unless the rewrite
// of the unchanged input gives the same bytes, so that resign can only ever
// change the set signature and what the manifest says about it.
func readBundle(dir string) (*Manifest, bundleInput, error) {
	var in bundleInput
	mraw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, in, err
	}
	var mf Manifest
	dec := json.NewDecoder(bytes.NewReader(mraw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&mf); err != nil {
		return nil, in, fmt.Errorf("%s: %w", manifestName, err)
	}
	if mf.Components == nil {
		return nil, in, errors.New("the release has no component set")
	}
	if mf.Bundle.File != bundleFileName(mf.Version) {
		return nil, in, fmt.Errorf("manifest: bundle.file %q does not match version", mf.Bundle.File)
	}
	built, err := time.Parse(time.RFC3339, mf.BuildDate)
	if err != nil {
		return nil, in, fmt.Errorf("manifest: build_date: %w", err)
	}
	tgz, err := os.ReadFile(filepath.Join(dir, mf.Bundle.File))
	if err != nil {
		return nil, in, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, in, err
	}
	data := map[string][]byte{}
	root := strings.TrimSuffix(mf.Bundle.File, ".tar.gz") + "/"
	for tr := tar.NewReader(zr); ; {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, in, err
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, in, err
		}
		data[strings.TrimPrefix(hdr.Name, root)] = b
	}
	c := &componentsInput{Files: setFilesOf(&mf), Data: data, KeyID: mf.Components.KeyID,
		Protocol: mf.Components.Protocol, RootsVersion: mf.Components.RootsVersion,
		SetNumber: mf.Components.SetNumber, SetSig: data[setSignatureName]}
	in = bundleInput{Binary: data["oarfish"], License: data["LICENSE"], Notices: data["THIRD_PARTY_NOTICES.txt"],
		Unit: data["oarfish.service"], Version: mf.Version, Commit: mf.Commit, Epoch: built.Unix(), Components: c,
		MinInstalledVersion: mf.Requirements.MinInstalledVersion, RequiresHelperProtocol: mf.Requirements.HelperProtocol}
	again, mfAgain, err := buildBundle(in)
	if err != nil {
		return nil, in, err
	}
	mj, err := marshalManifest(mfAgain)
	if err != nil {
		return nil, in, err
	}
	if !bytes.Equal(again, tgz) || !bytes.Equal(mj, mraw) {
		return nil, in, errors.New("bundle and manifest cannot be written again byte for byte; not rewriting them")
	}
	return &mf, in, nil
}

// signedNumber is the number of the line to sign: the bundle's, or 1 for a
// bundle whose set nobody signed yet.
func signedNumber(mf *Manifest) int64 { return max(mf.Components.SetNumber, 1) }

func runSetLine(args []string) error {
	fs := flag.NewFlagSet("setline", flag.ExitOnError)
	dir := fs.String("dir", "", "release directory")
	fs.Parse(args)
	if *dir == "" {
		return errors.New("setline: -dir is required")
	}
	mf, in, err := readBundle(*dir)
	if err != nil {
		return fmt.Errorf("setline: %w", err)
	}
	h, err := setHash(in.Components.Files)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(setLine(signedNumber(mf), h))
	return err
}

func runResign(args []string) error {
	fs := flag.NewFlagSet("resign", flag.ExitOnError)
	dir := fs.String("dir", "", "release directory, rewritten in place (a throwaway copy)")
	sigFile := fs.String("set-sig", "", "signature file of the line that setline prints")
	fs.Parse(args)
	if *dir == "" || *sigFile == "" {
		return errors.New("resign: -dir and -set-sig are required")
	}
	mf, in, err := readBundle(*dir)
	if err != nil {
		return fmt.Errorf("resign: %w", err)
	}
	sig, err := os.ReadFile(*sigFile)
	if err != nil {
		return err
	}
	id, _, err := sigPayload(sig)
	if err != nil {
		return fmt.Errorf("resign: %v", err)
	}
	in.Components.SetNumber, in.Components.SetSig, in.Components.KeyID = signedNumber(mf), sig, strings.ToLower(id)
	tgz, out, err := buildBundle(in)
	if err != nil {
		return err
	}
	mj, err := marshalManifest(out)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, out.Bundle.File), tgz, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(*dir, manifestName), mj, 0o644)
}
