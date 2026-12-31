package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShopInheritedGit(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	for _, key := range []string{"GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(parent, "other.git")
	t.Setenv("GIT_DIR", other)
	_, _, cleanup, err := createShop()
	if cleanup != nil {
		defer cleanup()
	}
	if _, statErr := os.Stat(other); !os.IsNotExist(statErr) {
		t.Fatal("demo initialized an inherited Git directory outside the disposable shop")
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestShopContainment(t *testing.T) {
	parent := t.TempDir()
	shop := filepath.Join(parent, "shop")
	if err := os.Mkdir(shop, 0700); err != nil {
		t.Fatal(err)
	}
	err := writeFiles(shop, files{"../outside": strPtr("change")})
	if _, statErr := os.Stat(filepath.Join(parent, "outside")); err == nil || !os.IsNotExist(statErr) {
		t.Fatal("proof wrote outside the disposable shop")
	}
}

func TestIncompleteShopRoot(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "child")
	for _, root := range []string{parent, child} {
		for _, rel := range []string{".proofmemory/ledger.jsonl", invoiceRel, "showcase/counterexamples/remove-code.patch", "showcase/counterexamples/remove-message.patch"} {
			if root == child && rel == invoiceRel {
				continue
			}
			file := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if findDemoRootFrom(child) != child {
		t.Fatal("missing invoice redirected the upgrade into the parent checkout")
	}
	other := filepath.Join(parent, "no-ledger")
	if err := os.MkdirAll(filepath.Join(other, "showcase"), 0700); err != nil {
		t.Fatal(err)
	}
	if findDemoRootFrom(other) != other {
		t.Fatal("missing ledger redirected the upgrade into the parent checkout")
	}
}
