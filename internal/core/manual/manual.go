// Package manual searches TNT's bundled engineering manual and formats index
// or search answers for the Manual tool, slash command and CLI.
package manual

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	DefaultLimit     = 5
	MaxLimit         = 12
	maxSnippetChars  = 180
	maxIndexChars    = 8000
	maxBodyReadBytes = 1 << 20
)

// Root is one manual directory; project pages take precedence over global pages
// with the same relative path.
type Root struct {
	Scope string
	Dir   string
}

// DomainInfo describes one manual domain and its index page.
type DomainInfo struct {
	Name    string
	Index   string
	Scope   string
	Summary string
}

// Match is one ranked manual page.
type Match struct {
	Path     string
	RelPath  string
	Domain   string
	Title    string
	Risk     string
	Tags     []string
	Symptoms []string
	Score    int
	Matched  []string
	Snippet  string
}

// Result is the outcome of a manual search.
type Result struct {
	Query         string
	Domain        string
	Matches       []Match
	Domains       []DomainInfo
	Roots         []Root
	RootIndexPath string
}

// indexFile is the generated machine index (index.json in a manual root or
// INDEX.json in a domain). It stores metadata only, never full page bodies.
type indexFile struct {
	Version int           `json:"version"`
	Domains []indexDomain `json:"domains,omitempty"`
	Pages   []indexPage   `json:"pages"`
}

type indexDomain struct {
	Name    string `json:"name"`
	Index   string `json:"index,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type indexPage struct {
	Path     string   `json:"path"`
	Domain   string   `json:"domain"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags,omitempty"`
	Symptoms []string `json:"symptoms,omitempty"`
	Risk     string   `json:"risk,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
}

// Roots returns existing manual directories, project first, then global.
func Roots() []Root {
	cwd, err := os.Getwd()
	project := ""
	if err == nil {
		project = filepath.Join(cwd, ".tnt", "manual")
	}
	global := filepath.Join(util.GetTntGlobalPath(), "manual")
	candidates := []Root{{Scope: "project", Dir: project}, {Scope: "global", Dir: global}}
	roots := make([]Root, 0, len(candidates))
	for _, root := range candidates {
		if root.Dir == "" {
			continue
		}
		if info, err := os.Stat(root.Dir); err == nil && info.IsDir() {
			roots = append(roots, root)
		}
	}
	return roots
}

// Domains lists domains that contain an INDEX.md, project copies first.
func Domains(roots []Root) []DomainInfo {
	seen := map[string]bool{}
	domains := []DomainInfo{}
	for _, root := range roots {
		entries, err := os.ReadDir(root.Dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if seen[name] {
				continue
			}
			index := filepath.Join(root.Dir, name, "INDEX.md")
			if _, err := os.Stat(index); err != nil {
				continue
			}
			seen[name] = true
			domains = append(domains, DomainInfo{
				Name:    name,
				Index:   index,
				Scope:   root.Scope,
				Summary: readSummary(index),
			})
		}
	}
	sort.SliceStable(domains, func(i, j int) bool { return domains[i].Name < domains[j].Name })
	return domains
}

func readSummary(indexPath string) string {
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		return truncate(strings.Join(strings.Fields(trimmed), " "), 160)
	}
	return ""
}

// RootIndex returns the root index content and path, preferring the project copy.
func RootIndex(roots []Root) (string, string) {
	for _, root := range roots {
		indexPath := filepath.Join(root.Dir, "INDEX.md")
		if data, err := os.ReadFile(indexPath); err == nil {
			return string(data), indexPath
		}
	}
	return "", ""
}

// Lookup is the single entry point used by the Manual tool and CLI: an empty
// query returns the root or domain index; otherwise it searches and formats hits.
func Lookup(query, domain string, limit int) string {
	roots := Roots()
	if len(roots) == 0 {
		return missingManualMessage()
	}
	query = strings.TrimSpace(query)
	domain = strings.TrimSpace(domain)
	if query == "" {
		if domain != "" {
			return formatDomainIndex(roots, domain)
		}
		return formatRootIndex(roots)
	}
	return FormatSearch(Search(query, domain, limit))
}

func missingManualMessage() string {
	return "The TNT engineering manual is not installed: neither .tnt/manual in this project nor ~/.tnt/manual exists. Continue with normal investigation; run the TNT installer or update to install the manual."
}

func formatRootIndex(roots []Root) string {
	var b strings.Builder
	b.WriteString("TNT engineering manual roots:\n")
	for _, root := range roots {
		fmt.Fprintf(&b, "- %s: %s\n", root.Scope, root.Dir)
	}
	content, indexPath := RootIndex(roots)
	if indexPath != "" {
		fmt.Fprintf(&b, "\nRoot index: %s\n\n%s", indexPath, truncate(content, maxIndexChars))
		return strings.TrimRight(b.String(), "\n")
	}
	domains := Domains(roots)
	b.WriteString("\nNo root INDEX.md found. Available domain indexes:\n")
	if len(domains) == 0 {
		b.WriteString("- none\n")
	}
	for _, domain := range domains {
		fmt.Fprintf(&b, "- %s: %s", domain.Name, domain.Index)
		if domain.Summary != "" {
			fmt.Fprintf(&b, " — %s", domain.Summary)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nCall Manual with a query to search pages, or open a domain INDEX.md to browse.")
	return b.String()
}

func formatDomainIndex(roots []Root, domain string) string {
	for _, info := range Domains(roots) {
		if strings.EqualFold(info.Name, domain) {
			data, err := os.ReadFile(info.Index)
			if err != nil {
				return fmt.Sprintf("Could not read domain index %s: %v", info.Index, err)
			}
			return fmt.Sprintf("Manual domain %s (%s):\n\n%s", info.Name, info.Index, truncate(string(data), maxIndexChars))
		}
	}
	names := make([]string, 0)
	for _, info := range Domains(roots) {
		names = append(names, info.Name)
	}
	if len(names) == 0 {
		names = append(names, "none")
	}
	return fmt.Sprintf("Manual domain %q not found. Available domains: %s. Call Manual with an empty query for the root index.", domain, strings.Join(names, ", "))
}

// Search ranks manual pages for query, optionally restricted to one domain.
func Search(query, domain string, limit int) Result {
	roots := Roots()
	result := Result{
		Query:   strings.TrimSpace(query),
		Domain:  strings.TrimSpace(domain),
		Domains: Domains(roots),
		Roots:   roots,
	}
	if _, indexPath := RootIndex(roots); indexPath != "" {
		result.RootIndexPath = indexPath
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}

	normalized := normalize(result.Query)
	tokens := tokenize(normalized)
	domainFilter := strings.ToLower(result.Domain)
	if indexed, ok := searchJSONIndex(roots, normalized, tokens, domainFilter, limit); ok && len(indexed) > 0 {
		result.Matches = indexed
		return result
	}
	seenRel := map[string]bool{}
	for _, root := range roots {
		err := filepath.WalkDir(root.Dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				if entry.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") || entry.Name() == "_TEMPLATE.md" {
				return nil
			}
			rel, err := filepath.Rel(root.Dir, path)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if seenRel[rel] {
				return nil
			}
			seenRel[rel] = true
			page := parsePage(path, rel, root.Scope)
			if domainFilter != "" && strings.ToLower(page.Domain) != domainFilter {
				return nil
			}
			match, ok := scorePage(page, normalized, tokens)
			if ok {
				result.Matches = append(result.Matches, match)
			}
			return nil
		})
		if err != nil {
			continue
		}
	}

	sort.SliceStable(result.Matches, func(i, j int) bool {
		if result.Matches[i].Score != result.Matches[j].Score {
			return result.Matches[i].Score > result.Matches[j].Score
		}
		return result.Matches[i].RelPath < result.Matches[j].RelPath
	})
	if len(result.Matches) > limit {
		result.Matches = result.Matches[:limit]
	}
	return result
}

func searchJSONIndex(roots []Root, normalized string, tokens []string, domainFilter string, limit int) ([]Match, bool) {
	found := false
	seen := map[string]bool{}
	matches := []Match{}
	for _, root := range roots {
		data, err := os.ReadFile(filepath.Join(root.Dir, "index.json"))
		if err != nil {
			continue
		}
		var index indexFile
		if err := json.Unmarshal(data, &index); err != nil {
			continue
		}
		found = true
		for _, entry := range index.Pages {
			rel := filepath.ToSlash(strings.TrimSpace(entry.Path))
			if rel == "" || seen[rel] {
				continue
			}
			seen[rel] = true
			domain := entry.Domain
			if domain == "" {
				if slash := strings.Index(rel, "/"); slash > 0 {
					domain = rel[:slash]
				}
			}
			if domainFilter != "" && strings.ToLower(domain) != domainFilter {
				continue
			}
			p := page{
				Path:     filepath.Join(root.Dir, filepath.FromSlash(rel)),
				RelPath:  rel,
				Domain:   domain,
				Title:    entry.Title,
				Risk:     entry.Risk,
				Tags:     entry.Tags,
				Symptoms: entry.Symptoms,
				Body:     strings.Join(entry.Keywords, " ") + " " + entry.Summary,
			}
			if p.Title == "" {
				p.Title = strings.TrimSuffix(filepath.Base(rel), ".md")
			}
			match, ok := scorePage(p, normalized, tokens)
			if !ok {
				continue
			}
			if entry.Summary != "" {
				match.Snippet = truncate(strings.Join(strings.Fields(entry.Summary), " "), maxSnippetChars)
			}
			matches = append(matches, match)
		}
	}
	if !found {
		return nil, false
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		return matches[i].RelPath < matches[j].RelPath
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, true
}

type page struct {
	Path     string
	RelPath  string
	Domain   string
	Title    string
	Risk     string
	Tags     []string
	Symptoms []string
	Body     string
	Headings string
}

type frontmatter struct {
	Title    string   `yaml:"title"`
	Domain   string   `yaml:"domain"`
	Tags     []string `yaml:"tags"`
	Symptoms []string `yaml:"symptoms"`
	Risk     string   `yaml:"risk"`
}

func parsePage(path, rel, _ string) page {
	data, err := os.ReadFile(path)
	if err != nil {
		return page{Path: path, RelPath: rel}
	}
	if len(data) > maxBodyReadBytes {
		data = data[:maxBodyReadBytes]
	}
	text := string(data)
	body := text
	meta := frontmatter{}
	if strings.HasPrefix(text, "---\n") || strings.HasPrefix(text, "---\r\n") {
		normalized := strings.ReplaceAll(text, "\r\n", "\n")
		if end := strings.Index(normalized[4:], "\n---"); end >= 0 {
			rawMeta := normalized[4 : 4+end]
			body = strings.TrimLeft(normalized[4+end+4:], "\n")
			_ = yaml.Unmarshal([]byte(rawMeta), &meta)
		}
	}
	domain := meta.Domain
	if domain == "" {
		if slash := strings.Index(rel, "/"); slash > 0 {
			domain = rel[:slash]
		}
	}
	title := meta.Title
	if title == "" {
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "# ") {
				title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "# "))
				break
			}
		}
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(rel), ".md")
	}
	headings := make([]string, 0)
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			headings = append(headings, strings.TrimSpace(line))
		}
	}
	return page{
		Path:     path,
		RelPath:  rel,
		Domain:   domain,
		Title:    title,
		Risk:     meta.Risk,
		Tags:     meta.Tags,
		Symptoms: meta.Symptoms,
		Body:     body,
		Headings: strings.Join(headings, "\n"),
	}
}

func scorePage(p page, normalized string, tokens []string) (Match, bool) {
	if normalized == "" {
		return Match{}, false
	}
	title := strings.ToLower(p.Title)
	tags := strings.ToLower(strings.Join(p.Tags, " "))
	symptoms := strings.ToLower(strings.Join(p.Symptoms, " "))
	headings := strings.ToLower(p.Headings)
	body := strings.ToLower(p.Body)
	pathText := strings.ToLower(p.RelPath + " " + p.Domain)

	score := 0
	matched := []string{}
	add := func(points int, field string) {
		score += points
		for _, existing := range matched {
			if existing == field {
				return
			}
		}
		matched = append(matched, field)
	}
	if strings.Contains(title, normalized) {
		add(40, "title")
	}
	if strings.Contains(symptoms, normalized) {
		add(35, "symptoms")
	}
	if strings.Contains(tags, normalized) {
		add(30, "tags")
	}
	if strings.Contains(pathText, normalized) {
		add(15, "path")
	}
	if strings.Contains(body, normalized) {
		add(8, "body")
	}
	for _, token := range tokens {
		if strings.Contains(title, token) {
			add(14, "title")
		}
		if strings.Contains(symptoms, token) {
			add(12, "symptoms")
		}
		if strings.Contains(tags, token) {
			add(10, "tags")
		}
		if strings.Contains(pathText, token) {
			add(6, "path")
		}
		if strings.Contains(headings, token) {
			add(5, "headings")
		}
		if count := strings.Count(body, token); count > 0 {
			if count > 5 {
				count = 5
			}
			add(count*2, "body")
		}
	}
	if score <= 0 {
		return Match{}, false
	}
	return Match{
		Path:     p.Path,
		RelPath:  p.RelPath,
		Domain:   p.Domain,
		Title:    p.Title,
		Risk:     p.Risk,
		Tags:     p.Tags,
		Symptoms: p.Symptoms,
		Score:    score,
		Matched:  matched,
		Snippet:  snippet(p.Body, normalized, tokens),
	}, true
}

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "to": true, "of": true, "in": true, "on": true,
	"for": true, "and": true, "or": true, "is": true, "are": true, "was": true, "be": true,
	"it": true, "this": true, "that": true, "with": true, "from": true, "how": true,
	"do": true, "does": true, "can": true, "i": true, "my": true, "me": true, "we": true,
	"you": true, "your": true, "when": true, "why": true, "what": true, "fix": true,
	"solve": true, "problem": true, "issue": true, "please": true, "help": true,
	"manual": true, "engineering": true,
}

func tokenize(normalized string) []string {
	tokens := []string{}
	seen := map[string]bool{}
	var current []rune
	flush := func() {
		if len(current) == 0 {
			return
		}
		token := strings.ToLower(string(current))
		current = current[:0]
		if len([]rune(token)) < 2 || stopWords[token] || seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}
	for _, r := range normalized {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			current = append(current, r)
		} else {
			flush()
		}
	}
	flush()
	if len(tokens) == 0 && normalized != "" {
		tokens = append(tokens, normalized)
	}
	return tokens
}

func normalize(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func snippet(body, normalized string, tokens []string) string {
	flat := strings.Join(strings.Fields(body), " ")
	lower := strings.ToLower(flat)
	pos := strings.Index(lower, normalized)
	if pos < 0 {
		for _, token := range tokens {
			if idx := strings.Index(lower, token); idx >= 0 {
				pos = idx
				break
			}
		}
	}
	if pos < 0 {
		return truncate(flat, maxSnippetChars)
	}
	start := pos - 100
	if start < 0 {
		start = 0
	}
	end := pos + len(normalized) + 120
	if end > len(flat) {
		end = len(flat)
	}
	if start > 0 {
		start = advanceToRuneBoundary(flat, start)
	}
	if end < len(flat) {
		end = retreatToRuneBoundary(flat, end)
	}
	text := strings.TrimSpace(flat[start:end])
	if start > 0 {
		text = "…" + text
	}
	if end < len(flat) {
		text += "…"
	}
	return truncate(text, maxSnippetChars)
}

func advanceToRuneBoundary(s string, index int) int {
	for index > 0 && index < len(s) && (s[index]&0xC0) == 0x80 {
		index++
	}
	return index
}

func retreatToRuneBoundary(s string, index int) int {
	for index > 0 && index < len(s) && (s[index]&0xC0) == 0x80 {
		index--
	}
	return index
}

func truncate(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	if limit < 2 {
		return text[:limit]
	}
	cut := limit - 1
	for cut > 0 && (text[cut]&0xC0) == 0x80 {
		cut--
	}
	return strings.TrimRight(text[:cut], " \t\n") + "…"
}

// FormatSearch renders a compact search result for the Manual tool and CLI.
func FormatSearch(result Result) string {
	if len(result.Roots) == 0 {
		return missingManualMessage()
	}
	var b strings.Builder
	header := fmt.Sprintf("Manual search: %q", result.Query)
	if result.Domain != "" {
		header += fmt.Sprintf(" (domain: %s)", result.Domain)
	}
	b.WriteString(header)
	b.WriteString("\n")
	if len(result.Matches) == 0 {
		b.WriteString("No matching manual page. Available domains: ")
		names := make([]string, 0, len(result.Domains))
		for _, domain := range result.Domains {
			names = append(names, domain.Name)
		}
		if len(names) == 0 {
			names = append(names, "none")
		}
		b.WriteString(strings.Join(names, ", "))
		b.WriteString(". Continue with normal investigation; do not force an unrelated page.")
		return b.String()
	}
	for i, match := range result.Matches {
		risk := match.Risk
		if risk == "" {
			risk = "unspecified"
		}
		fmt.Fprintf(&b, "%d. [%s] %s (risk: %s) — %s\n", i+1, match.Domain, match.Title, risk, match.Path)
		if match.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", match.Snippet)
		}
	}
	b.WriteString("Read the chosen page with Read before acting; if none fits, continue normal investigation.")
	return b.String()
}
