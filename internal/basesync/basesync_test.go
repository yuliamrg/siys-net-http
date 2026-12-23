package basesync

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

func TestConversionsKeepNativeValues(t *testing.T) {
	cases := []struct {
		conversion, raw string
		want            any
		warns           bool
	}{
		{"text_clean", `" Con \u00a0 espacios\t"`, "Con espacios", false},
		{"text_clean", `"C2026064\t05-Jun \n  Línea  dos\n"`, "C2026064 05-Jun\nLínea dos", false},
		{"text_clean", `"   "`, nil, false},
		{"text_clean", `""`, nil, false},
		{"text_clean", `12345678901`, "12345678901", false},
		{"text_clean", `{"a":1}`, nil, true},
		{"path_id", `{"_id":"x","name":"n"}`, "x", false},
		{"path_id", `"x"`, "x", false},
		{"path_id", `{}`, nil, true},
		{"flag_01", `true`, int64(1), false},
		{"flag_01", `"No"`, int64(0), false},
		{"flag_01", `null`, nil, true},
		{"integer_native", `"-3"`, int64(-3), false},
		{"integer_native", `2.5`, nil, true},
		{"count_integer", `"x"`, nil, false},
		{"number_decimal", `"3.5"`, 3.5, false},
		{"number_decimal", `"1.234,5"`, nil, true},
		{"timestamp_literal", `"2026-02-01T10:00:00.123Z"`, "2026-02-01T10:00:00.123Z", false},
		{"timestamp_literal", `"01/02/2026"`, nil, true},
	}
	for _, c := range cases {
		value, err := jsvalue.Parse([]byte(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		got, warning, err := convert(c.conversion, value)
		if err != nil || got != c.want || (warning != "") != c.warns {
			t.Errorf("%s(%s) = %#v, %q, %v", c.conversion, c.raw, got, warning, err)
		}
	}
	if _, _, err := convert("inventada", nil); err == nil {
		t.Error("una conversion desconocida debe rechazarse")
	}
}

func TestOpenRefusesWhileAnotherWriterHoldsTheLock(t *testing.T) {
	database := filepath.Join(t.TempDir(), "base.sqlite3")
	if err := os.WriteFile(database, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(database)
	if err != nil {
		t.Fatal(err)
	}
	other, err := acquire(context.Background(), resolved+".writer.lock")
	if err != nil {
		t.Fatal(err)
	}
	previous := lockWait
	lockWait = 200 * time.Millisecond
	defer func() { lockWait = previous }()
	_, err = Open(context.Background(), &Contract{}, database)
	if typed, ok := err.(*clierr.Error); !ok || typed.Code != "writer_busy" {
		t.Fatalf("se esperaba writer_busy: %v", err)
	}
	if err := unlockFile(other); err != nil {
		t.Fatal(err)
	}
	other.Close()
	store, err := Open(context.Background(), &Contract{}, database)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
}
