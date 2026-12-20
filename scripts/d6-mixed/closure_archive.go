package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func archiveClosure(directory string) error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	work := filepath.Join(repo, ".local", "d6-vm")
	directory, e = closureOwned(work, directory)
	if e != nil || !strings.HasPrefix(filepath.Base(directory), "d65-") {
		return fmt.Errorf("archive requires owned D6.5 result directory")
	}
	var result struct{ State string }
	if e = closureRead(filepath.Join(directory, "result.json"), &result); e != nil || result.State != "passed_with_limits" {
		return fmt.Errorf("archive requires completed qualified audit")
	}
	files := map[string][]byte{}
	for _, name := range []string{"result.json", "request-resolution.json", "table-digests.json", "world-watermarks.json"} {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return err
		}
		files[name] = data
	}
	for _, name := range []string{"broker-observations.json", "verification.json"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(directory), name))
		if err != nil {
			return err
		}
		files[name] = data
	}
	retained, e := filepath.Glob(filepath.Join(filepath.Dir(directory), "retained-*-result.json"))
	if e != nil {
		return e
	}
	if len(retained) > 0 {
		var regression []json.RawMessage
		for _, path := range retained {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var status struct{ State string }
			if json.Unmarshal(data, &status) != nil || status.State != "passed" {
				return fmt.Errorf("retained regression did not pass; preserve failure separately")
			}
			regression = append(regression, json.RawMessage(data))
		}
		files["retained-regressions.json"], e = json.MarshalIndent(regression, "", "  ")
		if e != nil {
			return e
		}
	}
	var verification struct {
		Passed, Failed, Skipped       int
		Vet, Build, Gofmt, PowerShell bool
	}
	if json.Unmarshal(files["verification.json"], &verification) != nil || verification.Passed == 0 || verification.Failed != 0 || !verification.Vet || !verification.Build || !verification.Gofmt || !verification.PowerShell {
		return fmt.Errorf("archive validation evidence incomplete")
	}
	index := map[string]any{}
	catalog := map[string]string{}
	sourcePaths, e := filepath.Glob(filepath.Join(work, "entry", "*", "manifest.json"))
	if e != nil {
		return e
	}
	results, e := filepath.Glob(filepath.Join(work, "entry", "*", "result*.json"))
	if e != nil {
		return e
	}
	sourcePaths = append(sourcePaths, results...)
	operations, e := filepath.Glob(filepath.Join(work, "rolling", "*", "operation-*.json"))
	if e != nil {
		return e
	}
	sourcePaths = append(sourcePaths, operations...)
	for _, pattern := range []string{"takeover-*/broker-resume.*.log", "broker-persistent-*.stderr.log", "broker.failed-rocksdb.json", "broker.before-persistent-*.json", "closure-*/retained-*.json", "closure-*/retained-*-tests.jsonl", "closure-*/retained-reuse-rejection.jsonl", "closure-*/plan-*.json", "closure-*/git-before.txt", "closure-*/d65-*/sanitized-*.zip.receipt.json", "rolling/*/packages.json", "rolling/*/v1.zip", "rolling/*/v2.zip"} {
		paths, err := filepath.Glob(filepath.Join(work, filepath.FromSlash(pattern)))
		if err != nil {
			return err
		}
		sourcePaths = append(sourcePaths, paths...)
	}
	for _, pattern := range []string{"scripts/d6-mixed/*.go", "scripts/d6-closure*.ps1", "scripts/d6-retained-regression.ps1", "services/d65_retained_test.go"} {
		paths, err := filepath.Glob(filepath.Join(repo, filepath.FromSlash(pattern)))
		if err != nil {
			return err
		}
		sourcePaths = append(sourcePaths, paths...)
	}
	failures := []map[string]any{}
	for _, path := range sourcePaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		catalog[filepath.ToSlash(relative)] = fmt.Sprintf("%x", sha256.Sum256(data))
		if strings.HasPrefix(filepath.Base(path), "result") || strings.HasPrefix(filepath.Base(path), "operation-") {
			var row struct {
				State, Run, Node, Role, Generation string
				Attempts                           []struct {
					Status int
				}
			}
			if json.Unmarshal(data, &row) != nil {
				return fmt.Errorf("invalid historical result JSON")
			}
			statuses := map[int]int{}
			for _, a := range row.Attempts {
				statuses[a.Status]++
			}
			failures = append(failures, map[string]any{"source": filepath.ToSlash(relative), "state": row.State, "run": row.Run, "node": row.Node, "role": row.Role, "generation": row.Generation, "http_status_counts": statuses, "raw_errors_and_responses": "retained locally; excluded from archive"})
		}
	}
	head, e := exec.Command("git", "rev-parse", "HEAD").Output()
	if e != nil {
		return e
	}
	patch, e := exec.Command("git", "diff", "--binary").Output()
	if e != nil {
		return e
	}
	index["git_head"] = strings.TrimSpace(string(head))
	index["uncommitted_tracked_diff_sha256"] = fmt.Sprintf("%x", sha256.Sum256(patch))
	index["source_sha256"] = catalog
	index["raw_sources_included"] = false
	index["new_commit_or_push"] = false
	files["evidence-index.json"], e = json.MarshalIndent(index, "", "  ")
	if e != nil {
		return e
	}
	files["history-summary.json"], e = json.MarshalIndent(failures, "", "  ")
	if e != nil {
		return e
	}
	// Scan against actual local secrets, without printing their values.
	var database struct{ Password, RootPassword string }
	if e = closureRead(filepath.Join(work, "database.json"), &database); e != nil {
		return e
	}
	secrets := []string{database.Password, database.RootPassword}
	for _, role := range []string{"api", "worker"} {
		var receipt struct{ ControlToken string }
		if e = closureRead(filepath.Join(work, "host-"+role+".json"), &receipt); e != nil {
			return e
		}
		secrets = append(secrets, receipt.ControlToken)
	}
	for _, name := range []string{"fixture", "fault-fixture"} {
		var f fixture
		if e = closureRead(filepath.Join(work, name, "fixture.json"), &f); e != nil {
			return e
		}
		for _, player := range f.Players {
			secrets = append(secrets, player.Token)
		}
	}
	key, e := os.ReadFile(filepath.Join(work, "entry", "control.key"))
	if e != nil {
		return e
	}
	secrets = append(secrets, strings.TrimSpace(string(key)), "-----BEGIN OPENSSH PRIVATE KEY-----", "-----BEGIN PRIVATE KEY-----", "-----BEGIN RSA PRIVATE KEY-----", "-----BEGIN EC PRIVATE KEY-----", "-----BEGIN ENCRYPTED PRIVATE KEY-----", "@tcp(", "Bearer ")
	var names []string
	for name, data := range files {
		if filepath.Base(name) != name {
			return fmt.Errorf("invalid archive member path")
		}
		for _, secret := range secrets {
			if len(secret) >= 4 && bytes.Contains(data, []byte(secret)) {
				return fmt.Errorf("archive secret scan rejected member %s", name)
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	var checksums strings.Builder
	for _, name := range names {
		fmt.Fprintf(&checksums, "%x  %s\n", sha256.Sum256(files[name]), name)
	}
	files["SHA256SUMS.txt"] = []byte(checksums.String())
	names = append(names, "SHA256SUMS.txt")
	archive := filepath.Join(directory, "sanitized-"+time.Now().UTC().Format("20060102T150405.000Z")+".zip")
	f, e := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	z := zip.NewWriter(f)
	for _, name := range names {
		member, err := z.Create(name)
		if err == nil {
			_, err = member.Write(files[name])
		}
		if err != nil {
			z.Close()
			f.Close()
			return err
		}
	}
	if e = z.Close(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	check, e := zip.OpenReader(archive)
	if e != nil {
		return e
	}
	defer check.Close()
	if len(check.File) != len(files) {
		return fmt.Errorf("archive member count mismatch")
	}
	for _, member := range check.File {
		r, err := member.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(r)
		r.Close()
		want, exists := files[member.Name]
		if err != nil || !exists || !bytes.Equal(data, want) {
			return fmt.Errorf("archive readback mismatch")
		}
	}
	data, e := os.ReadFile(archive)
	if e != nil {
		return e
	}
	if e = save(archive+".receipt.json", map[string]any{"archive": filepath.Base(archive), "sha256": fmt.Sprintf("%x", sha256.Sum256(data)), "members": len(files), "secret_scan": "passed against current database/control/identity secrets", "readback": "all members matched", "cleanup": "not performed", "d6_complete": false}); e != nil {
		return e
	}
	fmt.Printf("PASS sanitized archive: %d verified members; %s\n", len(files), archive)
	return nil
}
