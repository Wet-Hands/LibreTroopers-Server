package news

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store"
)

func newService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s := New(st)
	s.now = func() time.Time { return now }
	return s, &now
}

func at(t time.Time) *time.Time { return &t }

var gm = Writer{ID: "gm", CanPublish: true}

func TestDraftsScheduleAndPublish(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)

	draft, err := s.Create(ctx, gm, Draft{Title: "  Draft  ", Body: "Not yet.", Status: StatusDraft})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Title != "Draft" || draft.PublishAt.Valid || State(draft, *now) != StatusDraft {
		t.Fatalf("draft = %+v", draft)
	}
	live, err := s.Create(ctx, gm, Draft{Title: "Live", Body: "Out now.", Status: StatusPublished})
	if err != nil {
		t.Fatal(err)
	}
	if !live.PublishAt.Time.Equal(*now) || State(live, *now) != StatusPublished {
		t.Fatalf("live = %+v", live)
	}
	later, err := s.Create(ctx, gm, Draft{Title: "Later", Body: "Soon.", Status: StatusPublished, PublishAt: at(now.Add(time.Hour))})
	if err != nil {
		t.Fatal(err)
	}
	if State(later, *now) != StateScheduled {
		t.Fatalf("later is %s", State(later, *now))
	}
	// Sending a scheduled post out early.
	early, err := s.Create(ctx, gm, Draft{Title: "Early", Body: "x", Status: StatusPublished, PublishAt: at(now.Add(time.Hour))})
	if err != nil {
		t.Fatal(err)
	}
	if early, err = s.Update(ctx, gm, early.ID, Draft{Title: "Early", Body: "x", Status: StatusPublished, PublishAt: at(now.Add(time.Hour)), PublishNow: true}); err != nil || !early.PublishAt.Time.Equal(*now) {
		t.Fatalf("published early at %v, %v", early.PublishAt.Time, err)
	}
	if err := s.Delete(ctx, gm, early.ID); err != nil {
		t.Fatal(err)
	}

	titles := func() string {
		posts, total, err := s.Published(ctx, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range posts {
			names = append(names, p.Title)
		}
		if int(total) != len(posts) {
			t.Fatalf("total %d for %d posts", total, len(posts))
		}
		return strings.Join(names, ",")
	}
	if got := titles(); got != "Live" {
		t.Fatalf("public posts = %q, want only the published one", got)
	}
	if _, err := s.GetPublished(ctx, later.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a scheduled post can be read early: %v", err)
	}

	// Its time comes: it shows first, being the newest.
	*now = now.Add(time.Hour)
	if got := titles(); got != "Later,Live" {
		t.Fatalf("public posts = %q", got)
	}

	// Pinning puts a post first; archiving hides it.
	if _, err := s.Update(ctx, gm, live.ID, Draft{Title: "Live", Body: "Out now.", Status: StatusPublished, Pinned: true}); err != nil {
		t.Fatal(err)
	}
	if got := titles(); got != "Live,Later" {
		t.Fatalf("public posts = %q, want the pinned one first", got)
	}
	if _, err := s.Update(ctx, gm, later.ID, Draft{Title: "Later", Body: "Soon.", Status: StatusArchived}); err != nil {
		t.Fatal(err)
	}
	if got := titles(); got != "Live" {
		t.Fatalf("public posts = %q after archiving", got)
	}

	// Publishing a draft without a time publishes it now, even if the
	// draft had a planned time.
	planned, err := s.Update(ctx, gm, draft.ID, Draft{Title: "Draft", Body: "Not yet.", Status: StatusDraft, PublishAt: at(now.Add(48 * time.Hour))})
	if err != nil || !planned.PublishAt.Valid {
		t.Fatalf("planned draft = %+v, %v", planned, err)
	}
	published, err := s.Update(ctx, gm, draft.ID, Draft{Title: "Draft", Body: "Not yet.", Status: StatusPublished})
	if err != nil {
		t.Fatal(err)
	}
	if !published.PublishAt.Time.Equal(*now) {
		t.Fatalf("published at %v, want now", published.PublishAt.Time)
	}

	// Editing a published post keeps its time, even once it has passed.
	*now = now.Add(24 * time.Hour)
	edited, err := s.Update(ctx, gm, draft.ID, Draft{Title: "Fixed", Body: "Typo fixed.", Status: StatusPublished, PublishAt: at(published.PublishAt.Time)})
	if err != nil {
		t.Fatal(err)
	}
	if !edited.PublishAt.Time.Equal(published.PublishAt.Time) || edited.UpdatedAt.Equal(edited.CreatedAt) {
		t.Fatalf("edited = %+v", edited)
	}

	if err := s.Delete(ctx, gm, later.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, later.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted post still there: %v", err)
	}
	if err := s.Delete(ctx, gm, later.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting twice: %v", err)
	}
}

func TestRefusedPosts(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	cases := map[string]Draft{
		"no title":         {Title: " ", Body: "x", Status: StatusDraft},
		"two-line title":   {Title: "a\nb", Body: "x", Status: StatusDraft},
		"long title":       {Title: strings.Repeat("é", MaxTitleLength+1), Status: StatusDraft},
		"long body":        {Title: "t", Body: strings.Repeat("x", MaxBodyBytes+1), Status: StatusDraft},
		"empty and public": {Title: "t", Body: "  ", Status: StatusPublished},
		"unknown status":   {Title: "t", Body: "x", Status: "live"},
		"time has passed":  {Title: "t", Body: "x", Status: StatusPublished, PublishAt: at(now.Add(-time.Hour))},
		"too far ahead":    {Title: "t", Body: "x", Status: StatusPublished, PublishAt: at(now.Add(MaxScheduleAhead + time.Hour))},
	}
	for name, d := range cases {
		_, err := s.Create(ctx, gm, d)
		var e *Error
		if !errors.As(err, &e) || e.Code != "invalid_request" {
			t.Errorf("%s: err = %v, want invalid_request", name, err)
		}
	}
	// A time a moment ago, as a browser's "now" arrives, is fine.
	if _, err := s.Create(ctx, gm, Draft{Title: "t", Body: "x", Status: StatusPublished, PublishAt: at(now.Add(-30 * time.Second))}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, gm, 999, Draft{Title: "t", Status: StatusDraft}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("editing a missing post: %v", err)
	}
}

func TestPages(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	for i := range 7 {
		*now = now.Add(time.Minute)
		if _, err := s.Create(ctx, gm, Draft{Title: string(rune('a' + i)), Body: "x", Status: StatusPublished}); err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := s.Published(ctx, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if total != 7 || len(page) != 3 || page[0].Title != "d" || page[2].Title != "b" {
		t.Fatalf("page = %v (total %d)", page, total)
	}
	if page, _, _ := s.Published(ctx, 1000, 0); len(page) != 7 {
		t.Fatalf("a large limit returned %d posts", len(page))
	}
}
