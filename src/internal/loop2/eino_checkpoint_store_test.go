package loop2

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFileCheckpointStoreConcurrentSet(t *testing.T) {
	store, err := newFileCheckPointStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const writers = 16
	start := make(chan struct{})
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			payload := []byte(fmt.Sprintf("checkpoint-%02d-%s", i, strings.Repeat("x", 1024+i)))
			if err := store.Set(context.Background(), "shared", payload); err != nil {
				errs <- err
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Set: %v", err)
	}
	got, ok, err := store.Get(context.Background(), "shared")
	if err != nil || !ok {
		t.Fatalf("Get: ok=%v err=%v", ok, err)
	}
	if !strings.HasPrefix(string(got), "checkpoint-") {
		t.Fatalf("checkpoint corrupted: %q", got)
	}
	entries, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("temporary file leaked: %s", entry.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(store.dir, "shared.ckpt")); err != nil {
		t.Fatal(err)
	}
}

func TestFileCheckpointStoreHonorsCancellation(t *testing.T) {
	store, err := newFileCheckPointStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.Set(ctx, "cancelled", []byte("x")); err == nil {
		t.Fatal("Set with cancelled context should fail")
	}
	if _, ok, err := store.Get(context.Background(), "cancelled"); err != nil || ok {
		t.Fatalf("cancelled checkpoint must not exist: ok=%v err=%v", ok, err)
	}
}
