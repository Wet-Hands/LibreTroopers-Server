// Package news holds the galaxy's news posts. GMs write them in the admin
// panel, keep them as drafts, publish them now or at a set time, pin and
// archive them. Everyone can read the published ones, on the website and
// in the launcher. Every change goes in the audit log.
//
// A scheduled post is a published post whose time hasn't come: it shows
// from publish_at on, worked out when posts are read, so it appears on
// time even if the server was down at that moment.
package news

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Limits on a post.
const (
	// MaxTitleLength is in characters.
	MaxTitleLength = 200
	// MaxBodyBytes keeps a post well inside the API's request limit.
	MaxBodyBytes = 40_000
	// MaxPage is the most posts one public page returns.
	MaxPage = 50
	// MaxScheduleAhead is how far ahead a post can be scheduled.
	MaxScheduleAhead = 5 * 365 * 24 * time.Hour
	// pastSlack lets a time picked "now" in a browser arrive a little late.
	pastSlack = 2 * time.Minute
)

// A post's status, as stored. A published post whose time hasn't come
// is shown to GMs as scheduled (see State).
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"
	// StateScheduled is a published post waiting for its time.
	StateScheduled = "scheduled"
)

// ErrNotFound means there is no such post, or it isn't public yet.
var ErrNotFound = errors.New("no such post")

// Error is a refused change, with the HTTP status and stable code the
// API answers with.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func invalid(format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: fmt.Sprintf(format, args...)}
}

// Draft is what a GM writes: a new post, or the whole of an edited one.
type Draft struct {
	Title  string
	Body   string // Markdown
	Pinned bool
	// Status is StatusDraft, StatusPublished or StatusArchived.
	Status string
	// PublishAt is when a published post shows. Nil publishes it now, or
	// keeps the time of a post that was already published. A draft may keep
	// a planned time, which does nothing until it is published.
	PublishAt *time.Time
	// PublishNow publishes the post at the server's time, whatever
	// PublishAt says, such as a scheduled post sent out early.
	PublishNow bool
}

// State is the post's status as GMs see it: draft, scheduled, published
// or archived.
func State(p db.Post, now time.Time) string {
	if p.Status == StatusPublished && p.PublishAt.Valid && p.PublishAt.Time.After(now) {
		return StateScheduled
	}
	return p.Status
}

// Service reads and changes posts.
type Service struct {
	store *store.Store
	now   func() time.Time
}

// New returns a news service.
func New(st *store.Store) *Service {
	return &Service{store: st, now: func() time.Time { return time.Now().UTC() }}
}

// Now is the service's clock, so callers work out State with the same time.
func (s *Service) Now() time.Time { return s.now() }

// Published returns a page of public posts, pinned ones first, then
// newest first, and how many there are in all.
func (s *Service) Published(ctx context.Context, limit, offset int) ([]db.Post, int64, error) {
	limit = min(max(limit, 1), MaxPage)
	offset = max(offset, 0)
	now := sql.NullTime{Time: s.now(), Valid: true}
	var (
		posts []db.Post
		total int64
	)
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		if posts, err = q.ListPublishedPosts(ctx, db.ListPublishedPostsParams{Now: now, Limit: int64(limit), Offset: int64(offset)}); err != nil {
			return err
		}
		total, err = q.CountPublishedPosts(ctx, now)
		return err
	})
	return posts, total, err
}

// GetPublished returns a public post, or ErrNotFound.
func (s *Service) GetPublished(ctx context.Context, id int64) (db.Post, error) {
	p, err := s.store.GetPublishedPost(ctx, db.GetPublishedPostParams{ID: id, Now: sql.NullTime{Time: s.now(), Valid: true}})
	if errors.Is(err, sql.ErrNoRows) {
		return db.Post{}, ErrNotFound
	}
	return p, err
}

// List returns every post, for GMs, most recently changed first.
func (s *Service) List(ctx context.Context) ([]db.Post, error) {
	return s.store.ListAllPosts(ctx)
}

// Get returns any post, for GMs.
func (s *Service) Get(ctx context.Context, id int64) (db.Post, error) {
	p, err := s.store.GetPost(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Post{}, ErrNotFound
	}
	return p, err
}

// Writer is who changes a post, and whether they may publish: those who
// may not can only write drafts, and change and delete their own drafts.
type Writer struct {
	ID         string
	CanPublish bool
}

// mayChange refuses a change a writer who can't publish isn't allowed.
func (w Writer) mayChange(old *db.Post, newStatus string) error {
	if w.CanPublish {
		return nil
	}
	if newStatus != StatusDraft {
		return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "you can write drafts, but not publish, schedule or archive posts"}
	}
	if old != nil && (old.Status != StatusDraft || old.CreatedBy != w.ID) {
		return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "you can only change your own drafts"}
	}
	return nil
}

// Create saves a new post.
func (s *Service) Create(ctx context.Context, w Writer, d Draft) (db.Post, error) {
	actor := w.ID
	if err := w.mayChange(nil, d.Status); err != nil {
		return db.Post{}, err
	}
	now := s.now()
	clean, publishAt, err := check(d, now, db.Post{})
	if err != nil {
		return db.Post{}, err
	}
	var p db.Post
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		p, err = q.CreatePost(ctx, db.CreatePostParams{
			Title: clean.Title, Body: clean.Body, Pinned: boolInt(clean.Pinned), Status: clean.Status, PublishAt: publishAt,
			CreatedBy: actor, CreatedAt: now, UpdatedBy: actor, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		return admin.Audit(ctx, q, actor, "post.create", auditDetails(p))
	})
	return p, err
}

// Update replaces a post's title, body, status, time and pin.
func (s *Service) Update(ctx context.Context, w Writer, id int64, d Draft) (db.Post, error) {
	actor := w.ID
	now := s.now()
	var p db.Post
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		old, err := q.GetPost(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := w.mayChange(&old, d.Status); err != nil {
			return err
		}
		clean, publishAt, err := check(d, now, old)
		if err != nil {
			return err
		}
		p, err = q.UpdatePost(ctx, db.UpdatePostParams{
			ID: id, Title: clean.Title, Body: clean.Body, Pinned: boolInt(clean.Pinned), Status: clean.Status, PublishAt: publishAt,
			UpdatedBy: actor, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		details := auditDetails(p)
		if old.Status != p.Status {
			details["was"] = old.Status
		}
		return admin.Audit(ctx, q, actor, "post.update", details)
	})
	return p, err
}

// Delete removes a post for good. Archiving keeps it.
func (s *Service) Delete(ctx context.Context, w Writer, id int64) error {
	actor := w.ID
	return s.store.InTx(ctx, func(q *db.Queries) error {
		old, err := q.GetPost(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := w.mayChange(&old, StatusDraft); err != nil {
			return err
		}
		if _, err := q.DeletePost(ctx, id); err != nil {
			return err
		}
		return admin.Audit(ctx, q, actor, "post.delete", map[string]any{"id": old.ID, "title": old.Title, "status": old.Status})
	})
}

// check validates a draft and works out its publish time. old is the
// post as it is (empty for a new one): an edit may keep its time even
// once it has passed.
func check(d Draft, now time.Time, old db.Post) (Draft, sql.NullTime, error) {
	d.Title = strings.TrimSpace(d.Title)
	switch n := utf8.RuneCountInString(d.Title); {
	case n == 0:
		return d, sql.NullTime{}, invalid("a post needs a title")
	case n > MaxTitleLength:
		return d, sql.NullTime{}, invalid("the title can be at most %d characters", MaxTitleLength)
	case strings.ContainsFunc(d.Title, unicode.IsControl):
		return d, sql.NullTime{}, invalid("the title must be one line")
	}
	d.Body = strings.TrimRight(d.Body, " \t\r\n")
	if len(d.Body) > MaxBodyBytes {
		return d, sql.NullTime{}, invalid("the post can be at most %d bytes long", MaxBodyBytes)
	}
	if !utf8.ValidString(d.Body) {
		return d, sql.NullTime{}, invalid("the post isn't valid text")
	}
	switch d.Status {
	case StatusDraft, StatusPublished, StatusArchived:
	default:
		return d, sql.NullTime{}, invalid("status must be draft, published or archived")
	}
	if d.Status == StatusPublished && d.Body == "" {
		return d, sql.NullTime{}, invalid("a published post needs some text")
	}

	if d.PublishNow && d.Status == StatusPublished {
		return d, sql.NullTime{Time: now.Truncate(time.Second), Valid: true}, nil
	}
	if d.PublishAt == nil {
		switch d.Status {
		case StatusPublished:
			if old.Status == StatusPublished {
				return d, old.PublishAt, nil
			}
			return d, sql.NullTime{Time: now.Truncate(time.Second), Valid: true}, nil
		case StatusDraft:
			// A draft without a planned time.
			return d, sql.NullTime{}, nil
		}
		return d, old.PublishAt, nil
	}
	at := d.PublishAt.UTC().Truncate(time.Second)
	// Keeping a post's own time is always fine; a new time can't be in the
	// past, so a typo can't hide a post among old news.
	unchanged := old.PublishAt.Valid && at.Equal(old.PublishAt.Time.UTC().Truncate(time.Second))
	if !unchanged && d.Status == StatusPublished && at.Before(now.Add(-pastSlack)) {
		return d, sql.NullTime{}, invalid("that time has passed: publish the post now, or pick a later time")
	}
	if at.After(now.Add(MaxScheduleAhead)) {
		return d, sql.NullTime{}, invalid("a post can be scheduled at most %d years ahead", int(MaxScheduleAhead.Hours()/24/365))
	}
	return d, sql.NullTime{Time: at, Valid: true}, nil
}

func auditDetails(p db.Post) map[string]any {
	details := map[string]any{"id": p.ID, "title": p.Title, "status": p.Status, "pinned": p.Pinned == 1}
	if p.PublishAt.Valid {
		details["publish_at"] = p.PublishAt.Time.UTC().Format(time.RFC3339)
	}
	return details
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
