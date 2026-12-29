package contracts_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.naywee.com/contracts/v2"
)

// firstCallEnv names the schema a child process validates once, so a benchmark can time a first call in a fresh process.
const firstCallEnv = "CONTRACTS_FIRST_CALL"

func TestMain(m *testing.M) {
	if p := os.Getenv(firstCallEnv); p != "" {
		start := time.Now()
		err := contracts.Validate(p, []byte(`{}`))
		elapsed := time.Since(start)
		var invalid *contracts.Invalid
		if err != nil && !errors.As(err, &invalid) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(elapsed.Nanoseconds())
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// This test runs before any other test calls Validate, so each goroutine may be the first to ask for its schema, a fragment or what a schema refers to.
func TestValidateCompilesManySchemasFromManyGoroutinesAtOnce(t *testing.T) {
	samples, err := filepath.Glob("*/*/samples/*.json")
	if err != nil || len(samples) == 0 {
		t.Fatalf("no samples: %v", err)
	}
	// an app's settings file has its folder one deeper, <app>/config/<version>/
	settings, err := filepath.Glob("*/config/*/samples/*.json")
	if err != nil || len(settings) == 0 {
		t.Fatalf("no config samples: %v", err)
	}
	samples = append(samples, settings...)
	part := []byte(`{"apiVersion":"naywee/designer/design/v3","kind":"Note","metadata":{"id":"0123456789abcdef0123456789abcdef","name":"a-note","title":"A note"}}`)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			<-start
			if err := contracts.Validate(documentPart, part); err != nil {
				t.Errorf("%s: %v", documentPart, err)
			}
			var invalid *contracts.Invalid
			if err := contracts.Validate(documentPart, []byte(`{"kind":"Note"}`)); !errors.As(err, &invalid) {
				t.Errorf("%s: got %v, want *Invalid", documentPart, err)
			}
		})
	}
	for _, sample := range samples {
		name := strings.TrimSuffix(filepath.Base(sample), ".json")
		schema := filepath.ToSlash(filepath.Join(filepath.Dir(filepath.Dir(sample)), name+".schema.json"))
		doc, err := os.ReadFile(sample)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			<-start
			if err := contracts.Validate(schema, doc); err != nil {
				t.Errorf("%s: %v", sample, err)
			}
		})
	}
	close(start)
	wg.Wait()
}

// BenchmarkFirstValidate times the first Validate of a process: a small schema costs only itself, not every schema contracts holds.
func BenchmarkFirstValidate(b *testing.B) {
	for _, p := range []string{"envelope/v1/envelope.schema.json", documentPart} {
		b.Run(p, func(b *testing.B) {
			var total time.Duration
			for b.Loop() {
				cmd := exec.Command(os.Args[0], "-test.run=^$")
				cmd.Env = append(os.Environ(), firstCallEnv+"="+p)
				out, err := cmd.Output()
				if err != nil {
					b.Fatalf("%v: %s", err, out)
				}
				ns, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
				if err != nil {
					b.Fatal(err)
				}
				total += time.Duration(ns)
			}
			b.ReportMetric(float64(total.Microseconds())/float64(b.N), "µs/first-call")
		})
	}
}
