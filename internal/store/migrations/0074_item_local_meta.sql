-- 本地 .nfo 是否已经给条目写过元数据（1 有，0 没有）。
-- 以前用 scraped_at>0 区分「刮过 / 本地元数据写过」，但这样 TMDB 刮削会把
-- 本地 NFO 的内容当成自己写的再覆盖掉；单独一列让刮削知道哪些字段该让位。
ALTER TABLE items ADD COLUMN local_meta INTEGER NOT NULL DEFAULT 0;
