package store

import "testing"

// 本地 .nfo 优先级高于在线刮削：local_meta=1 的条目，NFO 已提供的字段
// 不能被 TMDB 刮削覆盖；NFO 没提供的空缺字段仍由 TMDB 补齐。
func TestLocalMetaProtectsFieldsFromScrape(t *testing.T) {
	db := newTestDB(t)
	seedPlaybackFixture(t, db)

	// 模拟扫描器：电影带 NFO（标题/简介/年份/时长/分级/类型/演员/本地海报），
	// 但没给评分、背景图。
	if err := db.UpsertItem(&Item{
		ID: "m1", LibraryID: "lib", ParentID: "lib", Type: TypeMovie,
		Name: "本地标题", OriginalTitle: "本地原名", Overview: "本地简介",
		ProductionYear: 2025, RunTimeTicks: 172 * 60 * 10_000_000,
		OfficialRating: "JP-18+", Genres: `["剧情"]`, People: `[{"Name":"本地演员","Type":"Actor"}]`,
		ImagePath: "local:/media/电影/本地标题/poster.jpg",
		ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// TMDB 刮削写回：已有本地值的字段保持不动，空缺字段（评分/背景图/首播日期）补齐。
	if err := db.UpdateItemMetadata("m1", MetadataUpdate{
		Overview:        "TMDB 简介",
		OriginalTitle:   "TMDB 原名",
		PremiereDate:    "2025-09-08",
		ProductionYear:  1999,
		CommunityRating: 7.1,
		RunTimeTicks:    90 * 60 * 10_000_000,
		ImagePath:       "images/abc123.jpg",
		BackdropPath:    "images/def456.jpg",
		Genres:          `["动作"]`,
		People:          `[{"Name":"TMDB 演员","Type":"Actor"}]`,
		OfficialRating:  "PG-13",
	}); err != nil {
		t.Fatal(err)
	}

	got, err := db.GetItem("m1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "本地标题" || got.Overview != "本地简介" || got.OriginalTitle != "本地原名" {
		t.Fatalf("local text fields overwritten: %+v", got)
	}
	if got.ProductionYear != 2025 || got.RunTimeTicks != 172*60*10_000_000 || got.OfficialRating != "JP-18+" {
		t.Fatalf("local year/runtime/rating overwritten: %+v", got)
	}
	if got.Genres != `["剧情"]` || got.People != `[{"Name":"本地演员","Type":"Actor"}]` {
		t.Fatalf("local genres/people overwritten: %q / %q", got.Genres, got.People)
	}
	if got.ImagePath != "local:/media/电影/本地标题/poster.jpg" {
		t.Fatalf("local poster overwritten: %q", got.ImagePath)
	}
	// 本地没提供的字段仍由 TMDB 补齐。
	if got.BackdropPath != "images/def456.jpg" || got.PremiereDate != "2025-09-08" || got.CommunityRating != 7.1 {
		t.Fatalf("empty local fields not filled: %+v", got)
	}
}

// 单集 NFO 的标题/简介/时长/封面不能被 TMDB 季刮削覆盖；本地没提供的字段照常补。
func TestLocalMetaProtectsEpisodeFieldsFromScrape(t *testing.T) {
	db := newTestDB(t)
	seedPlaybackFixture(t, db)

	if err := db.UpsertItem(&Item{
		ID: "e1", LibraryID: "lib", ParentID: "se1", Type: TypeEpisode,
		Name: "本地集标题", SeriesID: "s1", SeasonID: "se1", IndexNumber: 1, ParentIndexNumber: 1,
		Overview: "本地集简介", RunTimeTicks: 24 * 60 * 10_000_000,
		ImagePath: "local:/media/剧/Season 1/e1.jpg", ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.UpdateEpisodeMetadataMany([]EpisodeMetadataUpdate{
		{ID: "e1", Name: "TMDB 集标题", Overview: "TMDB 集简介", PremiereDate: "2024-01-01",
			RunTimeTicks: 30 * 60 * 10_000_000, ImagePath: "images/still.jpg",
			BackdropPath: "images/backdrop.jpg", OfficialRating: "TV-14"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := db.GetItem("e1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "本地集标题" || got.Overview != "本地集简介" || got.RunTimeTicks != 24*60*10_000_000 {
		t.Fatalf("local episode fields overwritten: %+v", got)
	}
	if got.ImagePath != "local:/media/剧/Season 1/e1.jpg" {
		t.Fatalf("local episode cover overwritten: %q", got.ImagePath)
	}
	if got.PremiereDate != "2024-01-01" || got.BackdropPath != "images/backdrop.jpg" || got.OfficialRating != "TV-14" {
		t.Fatalf("empty local episode fields not filled: %+v", got)
	}
}

// 本地元数据条目的海报/背景图不被海报回填/替换覆盖；面板手动换图仍生效。
func TestLocalMetaProtectsImagesFromBackfill(t *testing.T) {
	db := newTestDB(t)
	seedPlaybackFixture(t, db)

	if err := db.UpsertItem(&Item{
		ID: "m1", LibraryID: "lib", ParentID: "lib", Type: TypeMovie,
		Name: "电影", TmdbID: "123",
		ImagePath: "local:/media/电影/poster.jpg", BackdropPath: "local:/media/电影/fanart.jpg",
		ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.SetPoster("m1", "images/new.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplacePoster("local:/media/电影/poster.jpg", "images/new.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceBackdrop("m1", "local:/media/电影/fanart.jpg", "images/new-backdrop.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateItemBackdrop("m1", "images/new-backdrop.jpg"); err != nil {
		t.Fatal(err)
	}

	got, _ := db.GetItem("m1")
	if got.ImagePath != "local:/media/电影/poster.jpg" || got.BackdropPath != "local:/media/电影/fanart.jpg" {
		t.Fatalf("local images overwritten: %q / %q", got.ImagePath, got.BackdropPath)
	}

	// 用户手动换图/删图是明确操作，仍要生效。
	if err := db.SetItemImage("m1", "primary", "images/uploaded.jpg"); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetItem("m1")
	if got.ImagePath != "images/uploaded.jpg" {
		t.Fatalf("manual upload not applied: %q", got.ImagePath)
	}
}

// 手动重新识别/强制重刮会清掉 local_meta，让 TMDB 重新覆盖本地字段。
func TestResetScrapeClearsLocalMeta(t *testing.T) {
	db := newTestDB(t)
	seedPlaybackFixture(t, db)

	if err := db.UpsertItem(&Item{
		ID: "m1", LibraryID: "lib", ParentID: "lib", Type: TypeMovie,
		Name: "本地标题", Overview: "本地简介", ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.ResetItemScrape("m1"); err != nil {
		t.Fatal(err)
	}
	got, _ := db.GetItem("m1")
	if got.LocalMeta != 0 || got.ScrapedAt != 0 {
		t.Fatalf("reset item: local_meta=%d scraped_at=%d", got.LocalMeta, got.ScrapedAt)
	}
	if err := db.UpdateItemMetadata("m1", MetadataUpdate{Overview: "TMDB 简介"}); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetItem("m1")
	if got.Overview != "TMDB 简介" {
		t.Fatalf("after reset scrape should override: %q", got.Overview)
	}

	// 剧集级 ResetSeriesScrape 同样清掉剧集/季/单集的 local_meta。
	if err := db.UpsertItem(&Item{
		ID: "s1", LibraryID: "lib", ParentID: "lib", Type: TypeSeries,
		Name: "剧", Overview: "本地简介", ScrapedAt: 100, LocalMeta: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.ResetSeriesScrape("s1"); err != nil {
		t.Fatal(err)
	}
	s, _ := db.GetItem("s1")
	if s.LocalMeta != 0 || s.ScrapedAt != 0 {
		t.Fatalf("reset series: local_meta=%d scraped_at=%d", s.LocalMeta, s.ScrapedAt)
	}
}
