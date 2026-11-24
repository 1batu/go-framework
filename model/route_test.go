package model_test

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
)

// request is a route's request, with its parameters.
type request struct {
	context.Context
	params map[string]string
}

func (r request) PathValue(name string) string { return r.params[name] }

// SluggedPost is a post whose route key is its slug.
type SluggedPost struct {
	ID    int64
	Title string
	Slug  string
	Votes int64
}

func (SluggedPost) TableName() string    { return "modeltest_posts" }
func (SluggedPost) RouteKeyName() string { return "slug" }

func TestFromRouteFindsTheModelByItsRouteKey(t *testing.T) {
	each(t, func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		hello := find(t, conn, "hello")

		byID, err := model.FromRoute[Post](request{ctx, map[string]string{"post": "1"}}, "post")
		if err != nil || byID.ID != 1 {
			t.Errorf("FromRoute by ID found %+v (%v), want post 1", byID, err)
		}

		bySlug, err := model.FromRoute[SluggedPost](request{ctx, map[string]string{"post": "hello"}}, "post")
		if err != nil || bySlug.ID != hello.ID {
			t.Errorf("FromRoute by RouteKeyName found %+v (%v), want Hello", bySlug, err)
		}
		// The slug of a model with a RouteKeyName is its route key, so its
		// ID doesn't find it.
		if _, err := model.FromRoute[SluggedPost](request{ctx, map[string]string{"post": "1"}}, "post"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("FromRoute by an ID of a slugged post returned %v, want not found", err)
		}
		if key := model.RouteKey(&bySlug); key != "hello" {
			t.Errorf("RouteKey returned %v, want hello", key)
		}
		if key := model.RouteKey(&byID); key != int64(1) {
			t.Errorf("RouteKey of a post without RouteKeyName returned %#v, want its ID", key)
		}

		// FromRouteBy picks another column for one route, and parses the
		// parameter to the column's type.
		byVotes, err := model.FromRouteBy[Post](request{ctx, map[string]string{"votes": "99"}}, "votes", "votes")
		if err != nil || byVotes.Title != "Popular" {
			t.Errorf("FromRouteBy votes found %+v (%v), want Popular", byVotes, err)
		}
		if _, err := model.FromRouteBy[Post](request{ctx, map[string]string{"votes": "many"}}, "votes", "votes"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("FromRouteBy with an unparsable integer returned %v, want not found", err)
		}

		// A builder's clauses apply, so a public route finds only published
		// posts.
		drafts := request{ctx, map[string]string{"post": "draft"}}
		if _, err := model.Query[Post]().Scope(Published).FromRouteBy(drafts, "post", "slug"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("a published query found the draft (%v), want not found", err)
		}
	})
}

func TestARouteKeyNameThatIsNoColumnPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a RouteKeyName that names no column didn't panic")
		}
	}()
	model.Query[MisroutedPost]()
}

type MisroutedPost struct {
	ID    int64
	Title string
}

func (MisroutedPost) TableName() string    { return "modeltest_posts" }
func (MisroutedPost) RouteKeyName() string { return "permalink" }

func TestNestedRoutesFindTheParentsOwnChild(t *testing.T) {
	each(t, func(t *testing.T, conn *db.DB) {
		b := related(t, conn)
		ctx := conn.Context(t.Context())

		mine := request{ctx, map[string]string{"article": strconv.FormatInt(b.hello.ID, 10)}}
		article, err := model.Related[Article](&b.taylor, "articles").FromRoute(mine, "article")
		if err != nil || article.ID != b.hello.ID {
			t.Errorf("Taylor's article route found %+v (%v), want Hello", article, err)
		}
		theirs := request{ctx, map[string]string{"article": strconv.FormatInt(b.guest.ID, 10)}}
		if _, err := model.Related[Article](&b.taylor, "articles").FromRoute(theirs, "article"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("Taylor's article route found Abigail's article (%v), want not found", err)
		}
	})
}
