package vite

import (
	"context"
	"reflect"
	"testing"
)

func TestFindFreeVitePortSkipsOccupiedPorts(t *testing.T) {
	occupied := map[int]bool{5173: true, 5174: true}
	got, err := findFreeVitePort(func(port int) bool { return occupied[port] }, 5173, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got != 5175 {
		t.Fatalf("port = %d, want 5175", got)
	}
}

func TestFindFreeVitePortExhausted(t *testing.T) {
	got, err := findFreeVitePort(func(int) bool { return true }, 5173, 2)
	if err == nil {
		t.Fatalf("port = %d, want error when all ports are occupied", got)
	}
	if got != 0 {
		t.Fatalf("port = %d, want 0 on error", got)
	}
}

func TestDevServerArgs(t *testing.T) {
	got := devServerArgs(5173, "/my-app/")
	want := []string{"run", "dev", "--", "--port", "5173", "--base", "/my-app/"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	got = devServerArgs(5174, "")
	want = []string{"run", "dev", "--", "--port", "5174"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args without prefix = %v, want %v", got, want)
	}
}

func TestEnsureFrontendDevServerNeedsDir(t *testing.T) {
	if _, _, err := EnsureFrontendDevServer(context.Background(), Options{}); err == nil {
		t.Fatal("empty dir must be rejected")
	}
}
