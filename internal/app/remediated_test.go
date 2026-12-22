package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/billgrant/cg-dev-auth/internal/pipconf"
)

const (
	pyIndex  = "https://_token@libraries.cgr.dev/python/simple/"
	remIndex = "https://_token@libraries.cgr.dev/python-remediated/simple/"
)

func pythonStatus(e *Env) string {
	var b strings.Builder
	for _, c := range (&Python{}).Status(context.Background(), e, false) {
		b.WriteString(c.Name + "|" + c.Detail + "\n")
	}
	return b.String()
}

func TestPipRemediatedExtraIndex(t *testing.T) {
	for name, tc := range map[string]struct{ before, want string }{
		"none":           {"[global]\ntimeout = 30\n", remIndex},
		"other extras":   {"[global]\nextra-index-url = https://a.example/simple https://b.example/simple\n", remIndex + "\nhttps://a.example/simple\nhttps://b.example/simple"},
		"added by hand":  {"[global]\nextra-index-url = https://libraries.cgr.dev/python-remediated/simple\n", remIndex},
		"multi-line own": {"[global]\nextra-index-url = https://a.example/simple\n    https://b.example/simple\n", remIndex + "\nhttps://a.example/simple\nhttps://b.example/simple"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _, _, _ := fullEnv(t)
			e.Config.Ecosystems = []string{"python"}
			path := pipConfPath(e)
			if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			for range 2 { // installing again changes nothing
				if err := Install(ctx, e, InstallOptions{NoAgent: true}); err != nil {
					t.Fatal(err)
				}
				got := read(t, path)
				if v, _ := pipconf.Get(got, "extra-index-url"); v != tc.want {
					t.Fatalf("extra-index-url = %q, want %q", v, tc.want)
				}
				if v, _ := pipconf.Get(got, "index-url"); v != pyIndex {
					t.Fatalf("index-url = %q", v)
				}
			}
			warned := strings.Contains(pythonStatus(e), "pip.conf sets extra-index-url")
			if want := strings.Contains(tc.before, "example"); warned != want {
				t.Fatalf("warned = %v, want %v:\n%s", warned, want, pythonStatus(e))
			}
			if err := Off(ctx, e, nil); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); got != tc.before {
				t.Fatalf("after off:\n%s\nwant:\n%s", got, tc.before)
			}
		})
	}
}

func TestRemediatedOffRemovesOnlyOurs(t *testing.T) {
	e, _, _, _ := fullEnv(t)
	e.Config.Ecosystems = []string{"python"}
	ctx := context.Background()
	if err := Install(ctx, e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	e.Config.Remediated = false
	if err := Install(ctx, e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{pipConfPath(e), uvTomlPath(e)} {
		if s := read(t, p); strings.Contains(s, "python-remediated") || !strings.Contains(s, pyIndex) {
			t.Fatalf("%s:\n%s", p, s)
		}
	}
}

// Status after upgrading from v0.3, before running install again, and with a
// hand-edited uv.toml.
func TestStatusFlagsChangedOrder(t *testing.T) {
	e, _, _, _ := fullEnv(t)
	e.Config.Ecosystems = []string{"python"}
	e.Config.Remediated = false
	ctx := context.Background()
	if err := Install(ctx, e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	e.Config.Remediated = true
	st := pythonStatus(e)
	for _, want := range []string{"pip.conf|remediated builds not set up", "uv.toml|remediated builds not set up"} {
		if !strings.Contains(st, want) {
			t.Errorf("no %q in:\n%s", want, st)
		}
	}
	if err := Install(ctx, e, InstallOptions{NoAgent: true}); err != nil {
		t.Fatal(err)
	}
	st = pythonStatus(e)
	if strings.Contains(st, "not set up") || strings.Contains(st, "another index") || strings.Count(st, "+ python-remediated") != 2 {
		t.Fatalf("status after install:\n%s", st)
	}
	path := filepath.Join(e.Home, ".config", "uv", "uv.toml")
	s := read(t, path) + "\n[[index]]\nurl = \"https://corp.example/simple\"\nindex-strategy = \"first-index\"\n\n[pip]\nindex-strategy = \"first-index\"\n"
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	st = pythonStatus(e)
	for _, want := range []string{"another index, which can change", "where uv ignores it", "under [pip]"} {
		if !strings.Contains(st, want) {
			t.Errorf("no %q in:\n%s", want, st)
		}
	}
}
