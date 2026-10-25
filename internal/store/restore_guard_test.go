package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"auto-check-in/internal/domain"
)

func TestRestoreRejectsExistingSitesAndOrphanHistory(t *testing.T) {
	source, _, _ := testStore(t)
	addAccount(t, source, "source")
	ctx := context.Background()
	backup, err := source.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"custom_site", "edited_seed", "orphan_history"} {
		t.Run(kind, func(t *testing.T) {
			dest, _, _ := testStore(t)
			switch kind {
			case "custom_site", "edited_seed":
				site, err := dest.Site(ctx, "anyrouter")
				if err != nil {
					t.Fatal(err)
				}
				if kind == "custom_site" {
					site.ID, site.Version = "custom", 0
				}
				site.Name = "my custom site"
				if _, err = dest.SaveSite(ctx, site); err != nil {
					t.Fatal(err)
				}
			case "orphan_history":
				a, _ := addAccount(t, dest, "deleted")
				run, err := dest.Enqueue(ctx, a.ID, "manual", testNow)
				if err != nil {
					t.Fatal(err)
				}
				finish(t, dest, run.ID, domain.Result{Status: domain.Succeeded}, testNow)
				if err = dest.DeleteAccount(ctx, a.ID); err != nil {
					t.Fatal(err)
				}
			}
			before, err := dest.Export(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = dest.Restore(ctx, backup); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "新") {
				t.Fatal("restore accepted a nonempty instance without guidance", err)
			}
			after, err := dest.Export(ctx)
			if err != nil || jsonText(before.Sites) != jsonText(after.Sites) || jsonText(before.Runs) != jsonText(after.Runs) {
				t.Fatal("rejected restore changed existing data", err)
			}
		})
	}
}

func TestRestoreAllowsOnlyUnchangedDefaultSeeds(t *testing.T) {
	source, _, _ := testStore(t)
	backup, err := source.Export(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dest, _, _ := testStore(t)
	seed, _ := dest.Site(context.Background(), "anyrouter")
	if _, err = dest.SaveSite(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	if err = dest.Restore(context.Background(), backup); err != nil {
		t.Fatal("unchanged seed or its version prevented restore", err)
	}
}
