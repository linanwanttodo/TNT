package manual

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resolvedPath(t *testing.T, path string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupManualFixture(t *testing.T) (projectRoot, globalRoot string) {
	t.Helper()
	root := t.TempDir()
	projectRoot = filepath.Join(root, ".tnt", "manual")
	globalRoot = filepath.Join(root, "global", "manual")
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	writeFile(t, filepath.Join(globalRoot, "INDEX.md"), "# Manual Root\n\nGlobal root index.")
	writeFile(t, filepath.Join(globalRoot, "git", "INDEX.md"), "# Git Manual Index\n\nGit pages.")
	writeFile(t, filepath.Join(globalRoot, "git", "undo.md"), `---
title: Recover a lost commit
domain: git
tags: [git, reflog, reset]
symptoms:
  - "fatal: bad revision"
  - "回滚提交后找不到"
risk: medium
---

# Recover a lost commit

## Stop the bleeding
Run git reflog before any further reset.
`)
	writeFile(t, filepath.Join(globalRoot, "git", "reflog-chinese.md"), `---
title: Find a lost commit with reflog
domain: git
tags: [git, reflog]
symptoms:
  - "回滚提交后找不到"
risk: low
---

# Find a lost commit with reflog

Use git reflog to find the previous commit.
`)
	writeFile(t, filepath.Join(projectRoot, "git", "undo.md"), `---
title: Project undo commit
domain: git
tags: [git, reflog]
symptoms:
  - "local override symptom"
risk: low
---

# Project undo commit

Project-local page wins over the global copy.
`)
	writeFile(t, filepath.Join(projectRoot, "docker", "INDEX.md"), "# Docker Manual Index\n\nDocker pages.")
	writeFile(t, filepath.Join(projectRoot, "docker", "port.md"), `---
title: Port already in use
domain: docker
tags: [docker, ports]
symptoms:
  - "Bind for 0.0.0.0:8080 failed: port is already allocated"
risk: low
---

# Port already in use

Find the process holding the port before killing it.
`)
	return projectRoot, globalRoot
}

func TestLookupRootAndDomainIndex(t *testing.T) {
	setupManualFixture(t)
	root := Lookup("", "", DefaultLimit)
	if !strings.Contains(root, "Manual Root") || !strings.Contains(root, "Root index:") {
		t.Fatalf("root index lookup = %q", root)
	}
	domain := Lookup("", "docker", DefaultLimit)
	if !strings.Contains(domain, "Docker Manual Index") || !strings.Contains(domain, filepath.Join("docker", "INDEX.md")) {
		t.Fatalf("domain lookup = %q", domain)
	}
	missing := Lookup("", "nope", DefaultLimit)
	if !strings.Contains(missing, "Available domains") || !strings.Contains(missing, "git") {
		t.Fatalf("missing domain lookup = %q", missing)
	}
}

func TestSearchPrefersProjectPageAndFormatsPath(t *testing.T) {
	projectRoot, _ := setupManualFixture(t)
	result := Search("local override symptom git reflog", "git", 5)
	if len(result.Matches) == 0 {
		t.Fatal("expected a match")
	}
	first := result.Matches[0]
	wantPath := resolvedPath(t, filepath.Join(projectRoot, "git", "undo.md"))
	if resolvedPath(t, first.Path) != wantPath {
		t.Fatalf("first path = %q, want project override %q", first.Path, wantPath)
	}
	if first.Title != "Project undo commit" {
		t.Fatalf("title = %q", first.Title)
	}
	formatted := FormatSearch(result)
	if !strings.Contains(formatted, first.Path) || !strings.Contains(formatted, "Read the chosen page with Read") {
		t.Fatalf("formatted = %q", formatted)
	}
	if strings.Contains(formatted, "Recover a lost commit") {
		t.Fatalf("global duplicate leaked into results: %q", formatted)
	}
}

func TestSearchMatchesErrorAndChineseSymptoms(t *testing.T) {
	_, globalRoot := setupManualFixture(t)
	port := Search("port is already allocated", "docker", 5)
	if len(port.Matches) == 0 || port.Matches[0].Title != "Port already in use" {
		t.Fatalf("port search = %+v", port.Matches)
	}
	chinese := Search("回滚提交后找不到", "git", 5)
	if len(chinese.Matches) == 0 {
		t.Fatalf("Chinese symptom should match the global page: %+v", chinese.Matches)
	}
	if resolvedPath(t, chinese.Matches[0].Path) != resolvedPath(t, filepath.Join(globalRoot, "git", "reflog-chinese.md")) {
		t.Fatalf("Chinese match path = %q", chinese.Matches[0].Path)
	}
}

func TestSearchNoMatchAndMissingManual(t *testing.T) {
	setupManualFixture(t)
	none := Lookup("definitely not in the manual xyzzy", "", DefaultLimit)
	if !strings.Contains(none, "No matching manual page") || !strings.Contains(none, "Continue with normal investigation") {
		t.Fatalf("no-match text = %q", none)
	}

	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	oldWD, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })
	missing := Lookup("git", "", DefaultLimit)
	if !strings.Contains(missing, "not installed") {
		t.Fatalf("missing manual text = %q", missing)
	}
}

func TestSearchUsesJSONIndexWhenPresent(t *testing.T) {
	projectRoot, _ := setupManualFixture(t)
	writeFile(t, filepath.Join(projectRoot, "deploy", "tls.md"), "---\ntitle: TLS verify failed\ndomain: deploy\n---\n\n# TLS verify failed\n")
	index := "{\"version\":1,\"pages\":[{\"path\":\"deploy/tls.md\",\"domain\":\"deploy\",\"title\":\"TLS certificate verify failed\",\"tags\":[\"tls\",\"certificate\"],\"symptoms\":[\"x509: certificate signed by unknown authority\"],\"risk\":\"medium\",\"summary\":\"Check the trust store and intermediate chain before disabling verification.\",\"keywords\":[\"openssl\",\"ca bundle\"]}]}"
	writeFile(t, filepath.Join(projectRoot, "index.json"), index)
	result := Search("certificate signed by unknown authority", "deploy", 5)
	if len(result.Matches) == 0 {
		t.Fatal("expected JSON index match")
	}
	if resolvedPath(t, result.Matches[0].Path) != resolvedPath(t, filepath.Join(projectRoot, "deploy", "tls.md")) {
		t.Fatalf("path = %q", result.Matches[0].Path)
	}
	formatted := FormatSearch(result)
	if !strings.Contains(formatted, "Check the trust store") || !strings.Contains(formatted, filepath.Join("deploy", "tls.md")) {
		t.Fatalf("formatted = %q", formatted)
	}
}
