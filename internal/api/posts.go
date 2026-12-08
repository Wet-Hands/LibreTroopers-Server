package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/news"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ListPosts implements ServerInterface.
func (s *Server) ListPosts(w http.ResponseWriter, r *http.Request, params ListPostsParams) {
	limit, offset := 20, 0
	if params.Limit != nil {
		limit = *params.Limit
	}
	if params.Offset != nil {
		offset = *params.Offset
	}
	posts, total, err := s.deps.News.Published(r.Context(), limit, offset)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := PostPage{Posts: make([]Post, len(posts)), Total: total}
	for i, p := range posts {
		out.Posts[i] = publicPost(p)
	}
	// A scheduled post appears on its own, so clients always ask again.
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, out)
}

// GetPost implements ServerInterface.
func (s *Server) GetPost(w http.ResponseWriter, r *http.Request, id int64) {
	p, err := s.deps.News.GetPublished(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, publicPost(p))
}

// AdminListPosts implements ServerInterface.
func (s *Server) AdminListPosts(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.WritePosts, roles.PublishPosts); !ok {
		return
	}
	posts, err := s.deps.News.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := s.nameLookup(r.Context())
	now := s.deps.News.Now()
	out := AdminPostList{Posts: make([]AdminPost, len(posts))}
	for i, p := range posts {
		out.Posts[i] = adminPost(p, now, names)
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminGetPost implements ServerInterface.
func (s *Server) AdminGetPost(w http.ResponseWriter, r *http.Request, id int64) {
	if _, _, ok := s.require(w, r, roles.WritePosts, roles.PublishPosts); !ok {
		return
	}
	p, err := s.deps.News.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPost(p, s.deps.News.Now(), s.nameLookup(r.Context())))
}

// AdminCreatePost implements ServerInterface.
func (s *Server) AdminCreatePost(w http.ResponseWriter, r *http.Request) {
	gm, access, ok := s.require(w, r, roles.WritePosts, roles.PublishPosts)
	if !ok {
		return
	}
	var req PostDraft
	if !s.decode(w, r, &req) {
		return
	}
	p, err := s.deps.News.Create(r.Context(), writer(gm.PlayerID, access), draft(req))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, adminPost(p, s.deps.News.Now(), s.nameLookup(r.Context())))
}

// AdminUpdatePost implements ServerInterface.
func (s *Server) AdminUpdatePost(w http.ResponseWriter, r *http.Request, id int64) {
	gm, access, ok := s.require(w, r, roles.WritePosts, roles.PublishPosts)
	if !ok {
		return
	}
	var req PostDraft
	if !s.decode(w, r, &req) {
		return
	}
	p, err := s.deps.News.Update(r.Context(), writer(gm.PlayerID, access), id, draft(req))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPost(p, s.deps.News.Now(), s.nameLookup(r.Context())))
}

// AdminDeletePost implements ServerInterface.
func (s *Server) AdminDeletePost(w http.ResponseWriter, r *http.Request, id int64) {
	gm, access, ok := s.require(w, r, roles.WritePosts, roles.PublishPosts)
	if !ok {
		return
	}
	if err := s.deps.News.Delete(r.Context(), writer(gm.PlayerID, access), id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// failNews answers for the news service's errors.
func failNews(w http.ResponseWriter, err error) bool {
	var refused *news.Error
	switch {
	case errors.As(err, &refused):
		writeError(w, refused.Status, refused.Code, refused.Message)
	case errors.Is(err, news.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no such post")
	default:
		return false
	}
	return true
}

func draft(req PostDraft) news.Draft {
	d := news.Draft{Title: req.Title, Body: req.Body, Status: string(req.Status), PublishAt: req.PublishAt}
	if req.Pinned != nil {
		d.Pinned = *req.Pinned
	}
	if req.PublishNow != nil {
		d.PublishNow = *req.PublishNow
	}
	return d
}

func publicPost(p db.Post) Post {
	return Post{
		Id:          p.ID,
		Title:       p.Title,
		Body:        p.Body,
		Pinned:      p.Pinned == 1,
		PublishedAt: p.PublishAt.Time.UTC(),
		UpdatedAt:   p.UpdatedAt.UTC(),
	}
}

func adminPost(p db.Post, now time.Time, name func(string) string) AdminPost {
	out := AdminPost{
		Id:            p.ID,
		Title:         p.Title,
		Body:          p.Body,
		Pinned:        p.Pinned == 1,
		Status:        AdminPostStatus(p.Status),
		State:         AdminPostState(news.State(p, now)),
		CreatedBy:     p.CreatedBy,
		CreatedByName: name(p.CreatedBy),
		CreatedAt:     p.CreatedAt.UTC(),
		UpdatedBy:     p.UpdatedBy,
		UpdatedByName: name(p.UpdatedBy),
		UpdatedAt:     p.UpdatedAt.UTC(),
	}
	if p.PublishAt.Valid {
		t := p.PublishAt.Time.UTC()
		out.PublishAt = &t
	}
	return out
}

// nameLookup returns players' names by account ID, reading each account
// once; "" for an account that is gone.
func (s *Server) nameLookup(ctx context.Context) func(string) string {
	known := map[string]string{}
	return func(id string) string {
		if name, ok := known[id]; ok {
			return name
		}
		p, err := s.deps.Store.GetPlayer(ctx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			s.log.Warn("read a post's writer", "player", id, "err", err)
		}
		known[id] = p.Name
		return p.Name
	}
}

func writer(id string, access roles.Access) news.Writer {
	return news.Writer{ID: id, CanPublish: access.Has(roles.PublishPosts)}
}
