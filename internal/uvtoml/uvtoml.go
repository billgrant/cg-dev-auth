// Package uvtoml edits a user uv.toml.
//
// TOML requires top-level keys to come before any table, so cg-dev-auth owns
// two fenced blocks: one at the top of the file for keyring-provider, and one
// at the end for its [[index]] tables. Competing top-level lines (TOML rejects
// duplicate keys) and other [[index]] tables for the same Chainguard indexes
// are commented out, and restored on removal. The result is parsed before it
// is returned, so an edit never leaves an invalid file.
package uvtoml

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	topBegin    = "# >>> cg-dev-auth >>> (managed block: edit with cg-dev-auth, not by hand)"
	topEnd      = "# <<< cg-dev-auth <<<"
	indexBegin  = "# >>> cg-dev-auth index >>> (managed block: edit with cg-dev-auth, not by hand)"
	indexEnd    = "# <<< cg-dev-auth index <<<"
	disabledTag = "# cg-dev-auth disabled: "

	// IndexName and RemediatedName are the names of the managed [[index]]
	// tables.
	IndexName      = "chainguard"
	RemediatedName = "chainguard-remediated"

	// BestMatch makes uv compare versions across all indexes. An unpinned
	// package gets the newest version; an exact pin gets the remediated build
	// when there is one, because 3.1.2+cgr.1 satisfies ==3.1.2 and sorts above
	// 3.1.2. uv's default, first-index, stops at the first index that has the
	// package at all. "unsafe" refers to mixing in untrusted indexes; both of
	// these are Chainguard's.
	BestMatch = "unsafe-best-match"
)

// Settings is what the managed blocks contain.
type Settings struct {
	// IndexURL is the index URL, including the _token@ username the keyring
	// subprocess provider needs.
	IndexURL string
	// RemediatedURL is the index of CVE-remediated builds, in the same form;
	// empty to leave it out.
	RemediatedURL string
}

// cut removes the fenced block [begin, end] from content.
func cut(content, begin, end string) (string, error) {
	s := strings.Index(content, begin)
	if s < 0 {
		if strings.Contains(content, end) {
			return "", fmt.Errorf("found %q without its begin marker; fix the file by hand", end)
		}
		return content, nil
	}
	e := strings.Index(content[s:], end)
	if e < 0 {
		return "", fmt.Errorf("found a cg-dev-auth begin marker without its end marker; fix the file by hand")
	}
	stop := s + e + len(end)
	if stop < len(content) && content[stop] == '\n' {
		stop++
	}
	return content[:s] + content[stop:], nil
}

func strip(content string) (string, error) {
	c, err := cut(content, topBegin, topEnd)
	if err != nil {
		return "", err
	}
	return cut(c, indexBegin, indexEnd)
}

// mapTopLevel applies fn to the lines before the first table header (only
// those are top-level).
func mapTopLevel(content string, fn func(line string) string) string {
	lines := strings.SplitAfter(content, "\n")
	inTable := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			inTable = true
		}
		if !inTable {
			lines[i] = fn(l)
		}
	}
	return strings.Join(lines, "")
}

func setsKey(line, key string) bool {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, key) {
		return false
	}
	rest := strings.TrimSpace(t[len(key):])
	return strings.HasPrefix(rest, "=")
}

// enable puts back every line that was disabled.
func enable(content string) string {
	lines := strings.SplitAfter(content, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, disabledTag)
	}
	return strings.Join(lines, "")
}

// sameIndex reports whether two index URLs differ only in the username or a
// trailing slash.
func sameIndex(a, b string) bool {
	norm := func(s string) string {
		if u, err := url.Parse(s); err == nil {
			u.User = nil
			s = u.String()
		}
		return strings.TrimSuffix(s, "/")
	}
	return norm(a) == norm(b)
}

// disableIndexes comments out [[index]] tables for any of urls. Explicit
// indexes stay: uv uses them only for packages assigned to them by name.
func disableIndexes(content string, urls []string) string {
	lines := strings.SplitAfter(content, "\n")
	for i := 0; i < len(lines); i++ {
		if !isIndexHeader(lines[i]) {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "[") {
			end++
		}
		info, err := Parse(strings.Join(lines[i:end], ""))
		if err == nil && len(info.Index) == 1 && !info.Index[0].Explicit &&
			slices.ContainsFunc(urls, func(u string) bool { return sameIndex(u, info.Index[0].URL) }) {
			for j := i; j < end; j++ {
				if t := strings.TrimSpace(lines[j]); t != "" && !strings.HasPrefix(t, "#") {
					lines[j] = disabledTag + lines[j]
				}
			}
		}
		i = end - 1
	}
	return strings.Join(lines, "")
}

func isIndexHeader(line string) bool {
	t, _, _ := strings.Cut(line, "#")
	return strings.Join(strings.Fields(t), "") == "[[index]]"
}

// Apply returns content with the managed blocks set to s.
func Apply(content string, s Settings) (string, error) {
	rest, err := strip(content)
	if err != nil {
		return "", err
	}
	urls := []string{s.IndexURL}
	if s.RemediatedURL != "" {
		urls = append(urls, s.RemediatedURL)
	}
	rest = mapTopLevel(enable(rest), func(l string) string {
		if setsKey(l, "keyring-provider") || (s.RemediatedURL != "" && setsKey(l, "index-strategy")) {
			return disabledTag + l
		}
		return l
	})
	rest = disableIndexes(rest, urls)
	if rest != "" && !strings.HasSuffix(rest, "\n") {
		rest += "\n"
	}
	top := topBegin + "\n" + "keyring-provider = \"subprocess\"\n"
	if s.RemediatedURL != "" {
		top += fmt.Sprintf("index-strategy = %q\n", BestMatch)
	}
	top += topEnd + "\n"
	// The remediated index is the default, which uv always tries last. The
	// order doesn't matter to BestMatch, but if something overrides the
	// strategy with first-index, uv then uses the regular index alone instead
	// of getting stuck on old remediated versions.
	idx := indexBegin + "\n" + indexTable(IndexName, s.IndexURL, s.RemediatedURL == "")
	if s.RemediatedURL != "" {
		idx += "\n" + indexTable(RemediatedName, s.RemediatedURL, true)
	}
	idx += indexEnd + "\n"
	out := top + rest + idx
	if _, err := Parse(out); err != nil {
		return "", fmt.Errorf("refusing to write an invalid uv.toml: %w", err)
	}
	return out, nil
}

func indexTable(name, url string, isDefault bool) string {
	t := fmt.Sprintf("[[index]]\nname = %q\nurl = %q\n", name, url)
	if isDefault {
		t += "default = true\n"
	}
	return t + "authenticate = \"always\"\n"
}

// Remove returns content without the managed blocks and with lines it had
// disabled put back.
func Remove(content string) (string, error) {
	rest, err := strip(content)
	if err != nil {
		return "", err
	}
	return enable(rest), nil
}

// Managed reports whether content has the managed blocks.
func Managed(content string) bool {
	return strings.Contains(content, topBegin) || strings.Contains(content, indexBegin)
}

// Index is an [[index]] entry.
type Index struct {
	Name         string `toml:"name"`
	URL          string `toml:"url"`
	Default      bool   `toml:"default"`
	Explicit     bool   `toml:"explicit"`
	Authenticate string `toml:"authenticate"`
	// Strategy is a misplaced index-strategy: below an [[index]] header it
	// belongs to that table, and uv silently ignores it.
	Strategy string `toml:"index-strategy"`
}

// Info is what status reports from a uv.toml.
type Info struct {
	KeyringProvider string  `toml:"keyring-provider"`
	IndexStrategy   string  `toml:"index-strategy"`
	Index           []Index `toml:"index"`
	// Legacy pip-style settings, which compete with [[index]].
	IndexURL      string   `toml:"index-url"`
	ExtraIndexURL []string `toml:"extra-index-url"`
	// Pip is the [pip] table, which overrides the rest for `uv pip`.
	Pip struct {
		IndexStrategy string `toml:"index-strategy"`
	} `toml:"pip"`
}

// Parse decodes the settings status cares about.
func Parse(content string) (Info, error) {
	var info Info
	_, err := toml.Decode(content, &info)
	return info, err
}

// Named returns the [[index]] entry called name, if present.
func (i Info) Named(name string) (Index, bool) {
	for _, ix := range i.Index {
		if ix.Name == name {
			return ix, true
		}
	}
	return Index{}, false
}

// Managed returns the managed [[index]] entry for the regular index.
func (i Info) Managed() (Index, bool) { return i.Named(IndexName) }

// Others returns the indexes cg-dev-auth does not manage that uv searches for
// every package. Status reports them, since they can change what gets
// installed.
func (i Info) Others() []Index {
	var out []Index
	for _, ix := range i.Index {
		if !ix.Explicit && ix.Name != IndexName && ix.Name != RemediatedName {
			out = append(out, ix)
		}
	}
	return out
}
