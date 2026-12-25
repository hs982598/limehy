package scrape

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"lime/internal/config"
	"lime/internal/store"
)

// 本地 NFO 优先级高于在线刮削：已有 local_meta 的字段 TMDB 刮削不能覆盖，
// NFO 没给的字段仍由 TMDB 补齐；本地封面也不应再下载剧照。
func TestScrapeYieldsToLocalMeta(t *testing.T) {
	var imageRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/123":
			_, _ = io.WriteString(w, `{"id":123,"title":"TMDB 标题","original_title":"TMDB 原名","overview":"TMDB 简介","release_date":"2020-01-02","vote_average":8.5,"runtime":120,"poster_path":"/p.jpg","backdrop_path":"/b.jpg"}`)
		case "/movie/123/images":
			_, _ = io.WriteString(w, `{"logos":[{"file_path":"/l.png","iso_639_1":"zh"}]}`)
		case "/tv/123":
			_, _ = io.WriteString(w, `{"id":123,"name":"TMDB 剧名","overview":"TMDB 剧简介","first_air_date":"2020-01-02","vote_average":8.5,"poster_path":"/p.jpg","backdrop_path":"/b.jpg"}`)
		case "/tv/123/images":
			_, _ = io.WriteString(w, `{"logos":[{"file_path":"/l.png","iso_639_1":"zh"}]}`)
		case "/tv/123/season/1":
			_, _ = io.WriteString(w, `{"season_number":1,"episodes":[{"episode_number":1,"name":"TMDB 集名","overview":"TMDB 集简介","still_path":"/s.jpg","air_date":"2020-01-02","runtime":24}]}`)
		default:
			if strings.HasSuffix(r.URL.Path, ".jpg") || strings.HasSuffix(r.URL.Path, ".png") {
				imageRequests.Add(1)
				_, _ = io.WriteString(w, "IMG")
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	lib, err := db.UpsertLibrary("test", "/strm", "mixed")
	if err != nil {
		t.Fatal(err)
	}

	// 电影：本地 NFO 提供了标题/简介/年份/时长/分级/海报；没给评分和背景图。
	if err := db.UpsertItem(&store.Item{
		ID: "m1", LibraryID: lib.ID, ParentID: lib.ID, Type: store.TypeMovie,
		Name: "本地标题", Overview: "本地简介", ProductionYear: 2025,
		OfficialRating: "JP-18+", ImagePath: "local:/media/电影/poster.jpg",
		TmdbID: "123", ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}
	// 剧集 + 单集：tvshow.nfo 与单集 NFO 给了剧名/简介/单集名/封面。
	if err := db.UpsertItem(&store.Item{
		ID: "s1", LibraryID: lib.ID, ParentID: lib.ID, Type: store.TypeSeries,
		Name: "本地剧名", Overview: "本地剧简介", TmdbID: "123", ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertItem(&store.Item{
		ID: "se1", LibraryID: lib.ID, ParentID: "s1", Type: store.TypeSeason,
		Name: "第 1 季", SeriesID: "s1", IndexNumber: 1, TmdbID: "123",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertItem(&store.Item{
		ID: "e1", LibraryID: lib.ID, ParentID: "se1", Type: store.TypeEpisode,
		Name: "本地集名", Overview: "本地集简介", SeriesID: "s1", SeasonID: "se1",
		IndexNumber: 1, ParentIndexNumber: 1, ImagePath: "local:/media/剧/e1.jpg",
		ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}

	s := New(config.Config{
		DataDir:       t.TempDir(),
		TMDBAPIKeys:   []string{"test-key"},
		TMDBLanguage:  "zh-CN",
		TMDBBaseURL:   srv.URL,
		TMDBImageBase: srv.URL,
	}, db, slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError})))
	s.paceInterval = 0
	s.episodeStills = true

	ctx := context.Background()
	movie, _ := db.GetItem("m1")
	series, _ := db.GetItem("s1")
	season, _ := db.GetItem("se1")
	if err := s.scrapeMovie(ctx, movie); err != nil {
		t.Fatalf("scrapeMovie: %v", err)
	}
	if err := s.scrapeSeries(ctx, series); err != nil {
		t.Fatalf("scrapeSeries: %v", err)
	}
	if err := s.scrapeSeason(ctx, season); err != nil {
		t.Fatalf("scrapeSeason: %v", err)
	}

	m, _ := db.GetItem("m1")
	if m.Name != "本地标题" || m.Overview != "本地简介" || m.ProductionYear != 2025 || m.OfficialRating != "JP-18+" {
		t.Fatalf("movie local fields overwritten: %+v", m)
	}
	if m.ImagePath != "local:/media/电影/poster.jpg" {
		t.Fatalf("movie local poster overwritten: %q", m.ImagePath)
	}
	if m.BackdropPath == "" || m.CommunityRating == 0 {
		t.Fatalf("movie empty fields should be filled by TMDB: %+v", m)
	}

	ser, _ := db.GetItem("s1")
	if ser.Name != "本地剧名" || ser.Overview != "本地剧简介" {
		t.Fatalf("series local fields overwritten: %+v", ser)
	}
	if !strings.HasPrefix(ser.ImagePath, "images/") {
		t.Fatalf("series poster should be filled when local has none: %q", ser.ImagePath)
	}

	ep, _ := db.GetItem("e1")
	if ep.Name != "本地集名" || ep.Overview != "本地集简介" {
		t.Fatalf("episode local fields overwritten: %+v", ep)
	}
	if ep.ImagePath != "local:/media/剧/e1.jpg" {
		t.Fatalf("episode local cover overwritten: %q", ep.ImagePath)
	}
	// 单集本地封面存在时不应下载 TMDB 剧照（s.jpg）。
	// 电影/剧集本地没给的背景图和剧集海报仍会下载（2 张）。
	if n := imageRequests.Load(); n != 2 {
		t.Fatalf("downloaded %d images, want 2 (no episode still for local cover)", n)
	}
}
