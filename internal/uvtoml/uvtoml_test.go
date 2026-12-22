package uvtoml

import (
	"strings"
	"testing"
)

const pyURL = "https://_token@libraries.cgr.dev/python/simple/"

func TestApplyEmpty(t *testing.T) {
	out, err := Apply("", Settings{IndexURL: pyURL})
	if err != nil {
		t.Fatal(err)
	}
	info, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	ix, ok := info.Managed()
	if info.KeyringProvider != "subprocess" || !ok || ix.URL != pyURL || !ix.Default || ix.Authenticate != "always" {
		t.Fatalf("info = %+v\n%s", info, out)
	}
	back, _ := Remove(out)
	if back != "" {
		t.Fatalf("Remove = %q", back)
	}
}

func TestApplyKeepsUserTopLevelKeysTopLevel(t *testing.T) {
	orig := "# user settings\nnative-tls = true\nkeyring-provider = \"disabled\"\n\n[pip]\ncompile-bytecode = true\n"
	out, err := Apply(orig, Settings{IndexURL: pyURL})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, disabledTag+`keyring-provider = "disabled"`) {
		t.Fatalf("competing key not disabled:\n%s", out)
	}
	info, err := Parse(out)
	if err != nil || info.KeyringProvider != "subprocess" {
		t.Fatalf("parse: %+v %v", info, err)
	}
	// Idempotent.
	again, err := Apply(out, Settings{IndexURL: pyURL})
	if err != nil || again != out {
		t.Fatalf("not idempotent:\n%s\nvs\n%s", out, again)
	}
	back, err := Remove(out)
	if err != nil || back != orig {
		t.Fatalf("Remove:\n%q\nwant\n%q", back, orig)
	}
}

func TestOthers(t *testing.T) {
	orig := "[[index]]\nname = \"corp\"\nurl = \"https://corp.example/simple\"\ndefault = true\n"
	out, err := Apply(orig, Settings{IndexURL: pyURL})
	if err != nil {
		t.Fatal(err)
	}
	info, _ := Parse(out)
	if d := info.Others(); len(d) != 1 || d[0].URL != "https://corp.example/simple" || !d[0].Default {
		t.Fatalf("Others = %v", d)
	}
}

func TestInvalidInputIsRejected(t *testing.T) {
	if _, err := Apply("this is = = not toml\n", Settings{IndexURL: pyURL}); err == nil {
		t.Fatal("expected error")
	}
}

const remURL = "https://_token@libraries.cgr.dev/python-remediated/simple/"

func both() Settings { return Settings{IndexURL: pyURL, RemediatedURL: remURL} }

// A real uv.toml: v0.3 managed blocks plus hand-added Chainguard indexes, with
// index-strategy first below an [[index]] header (where uv ignores it), then
// in the right place.
func TestApplyReplacesHandAddedChainguardIndexes(t *testing.T) {
	const (
		top      = topBegin + "\nkeyring-provider = \"subprocess\"\n" + topEnd + "\n"
		strategy = "index-strategy = \"unsafe-best-match\"\n"
		hand     = "[[index]]\nurl = \"https://libraries.cgr.dev/python-remediated/simple/\"\nauthenticate = \"always\"\n"
		hand2    = "\n[[index]]\nurl = \"https://libraries.cgr.dev/python/simple/\"\nauthenticate = \"always\"\n"
		managed  = indexBegin + "\n[[index]]\nname = \"chainguard\"\nurl = \"" + pyURL + "\"\ndefault = true\nauthenticate = \"always\"\n" + indexEnd + "\n"
	)
	for name, user := range map[string]string{
		"no strategy": hand + hand2,
		"misplaced":   hand + strategy + hand2,
		"top level":   strategy + "\n" + hand + hand2,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := Apply(top+user+managed, both())
			if err != nil {
				t.Fatal(err)
			}
			info, err := Parse(out)
			if err != nil {
				t.Fatal(err)
			}
			if info.IndexStrategy != BestMatch || len(info.Index) != 2 || len(info.Others()) != 0 {
				t.Fatalf("info = %+v\n%s", info, out)
			}
			// Remediated last, so a first-index override falls back to python.
			if ix := info.Index; ix[0].URL != pyURL || ix[0].Default || ix[1].URL != remURL || !ix[1].Default {
				t.Fatalf("index order:\n%s", out)
			}
			if again, err := Apply(out, both()); err != nil || again != out {
				t.Fatalf("not idempotent (%v):\n%s\nvs\n%s", err, out, again)
			}
			if back, err := Remove(out); err != nil || back != user {
				t.Fatalf("Remove (%v):\n%q\nwant\n%q", err, back, user)
			}
		})
	}
}

func TestApplyLeavesOtherIndexesAlone(t *testing.T) {
	orig := "[[index]] # corp\nurl = \"https://corp.example/simple\"\n\n[[index]]\nname = \"pinned\"\nurl = \"https://libraries.cgr.dev/python/simple\"\nexplicit = true\n\n[pip]\ncompile-bytecode = true\n"
	out, err := Apply(orig, both())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, orig) {
		t.Fatalf("user tables changed:\n%s", out)
	}
	info, _ := Parse(out)
	if o := info.Others(); len(o) != 1 || o[0].URL != "https://corp.example/simple" {
		t.Fatalf("Others = %+v", o)
	}
}

// Turning remediated off goes back to one index and the user's own strategy.
func TestApplyRemediatedOff(t *testing.T) {
	orig := "index-strategy = \"first-index\"\n"
	on, err := Apply(orig, both())
	if err != nil {
		t.Fatal(err)
	}
	off, err := Apply(on, Settings{IndexURL: pyURL})
	if err != nil {
		t.Fatal(err)
	}
	info, _ := Parse(off)
	if info.IndexStrategy != "first-index" || len(info.Index) != 1 || !info.Index[0].Default {
		t.Fatalf("info = %+v\n%s", info, off)
	}
}
