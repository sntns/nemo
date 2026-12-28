package engine

import (
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/records/file"
)

func TestListStacksUnreadableRecords(t *testing.T) {
	// Given two installed stacks, one of which has damaged records
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	blog := Stack{Manifest: decodeManifest(t, shopManifest)}
	blog.Manifest.Name = "blog"
	for _, stack := range []Stack{shop, blog} {
		_, err := world.engine.Up(t.Context(), stack, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}
	recordsStore := file.New(filepath.Join(world.engine.home, "blog", "records"))
	err := recordsStore.Put(t.Context(), []byte("{"))
	if err != nil {
		t.Fatal(err)
	}

	// When the stacks are listed
	stacks, err := world.engine.ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	// Then both are there, and the damaged one has an error
	if len(stacks) != 2 {
		t.Fatalf("expected two stacks, got %+v", stacks)
	}
	listedBlog := stacks[0]
	if listedBlog.Name != "blog" {
		t.Errorf("expected blog first, got %s", listedBlog.Name)
	}
	if listedBlog.Error == "" {
		t.Error("expected an error for blog, got none")
	}
	listedShop := stacks[1]
	if listedShop.Name != "shop" {
		t.Errorf("expected shop second, got %s", listedShop.Name)
	}
	if listedShop.Error != "" {
		t.Errorf("expected no error for shop, got %s", listedShop.Error)
	}
	if listedShop.Installations == 0 {
		t.Error("expected the installations of shop, got none")
	}
}
