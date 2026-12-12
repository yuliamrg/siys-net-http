package appdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirPrefersConfigDir(t *testing.T) {
	tmp := t.TempDir()
	env := func(k string) string {
		return map[string]string{"SIYS_CONFIG_DIR": tmp, "APPDATA": "x"}[k]
	}
	got, err := Dir(env)
	if err != nil || got != tmp {
		t.Fatalf("Dir = %q, %v; want %q", got, err, tmp)
	}
}

func TestDirFallsBackToAppData(t *testing.T) {
	tmp := t.TempDir()
	env := func(k string) string {
		return map[string]string{"APPDATA": tmp, "XDG_CONFIG_HOME": tmp, "HOME": tmp}[k]
	}
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	got, err := Dir(env)
	if err != nil || got != filepath.Join(tmp, "SIYS") {
		t.Fatalf("Dir = %q, %v", got, err)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("Dir no debe crear la carpeta")
	}
}

func TestParseDotEnv(t *testing.T) {
	input := strings.Join([]string{"# c", "A=1", "export B = dos # nota", `C="x y # z"`, "D='q'", `E="a\nb"`, "F=", "=bad", "nolinea"}, "\n")
	got := ParseDotEnv(input)
	want := map[string]string{"A": "1", "B": "dos", "C": "x y # z", "D": "q", "E": "a\nb", "F": ""}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestLayerPrefersRealEnv(t *testing.T) {
	env := Layer(func(k string) string { return map[string]string{"A": "real"}[k] }, map[string]string{"A": "file", "B": "file"})
	if env("A") != "real" || env("B") != "file" || env("C") != "" {
		t.Fatal("prioridad incorrecta")
	}
}

func TestLoadDotEnvMissing(t *testing.T) {
	got, err := LoadDotEnv(filepath.Join(t.TempDir(), "no.env"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
