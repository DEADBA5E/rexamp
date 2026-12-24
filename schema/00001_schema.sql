-- +goose Up
PRAGMA user_version = 1;

CREATE TABLE catalogs (
  created_at DATETIME,
  kind TEXT NOT NULL,
  name TEXT,
  source_audio_path TEXT,
  source_audio_sha256 TEXT,
  source_uri TEXT,
  updated_at DATETIME,
  uuid TEXT NOT NULL PRIMARY KEY,
  CHECK (kind IS NOT 'main' OR (source_uri IS NULL AND source_audio_path IS NULL AND source_audio_sha256 IS NULL))
);
CREATE UNIQUE INDEX catalogs_main_unique ON catalogs(kind) WHERE kind = 'main';
CREATE UNIQUE INDEX catalogs_source_uri_unique ON catalogs(source_uri) WHERE source_uri IS NOT NULL;

-- The main catalog represents this database. Its UUIDv7 is generated here so any SQLite client can create a valid file.
INSERT INTO catalogs (kind, name, uuid)
SELECT
  'main',
  'main',
  lower(
    substr(t, 1, 8) || '-' || substr(t, 9, 4) || '-7' || substr(r, 1, 3) || '-' ||
    substr('89ab', 1 + abs(random()) % 4, 1) || substr(r, 4, 3) || '-' || substr(r, 7, 12)
  )
FROM (
  SELECT
    printf('%012x', CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)) AS t,
    hex(randomblob(9)) AS r
);

CREATE TABLE catalog_files (
  catalog_uuid TEXT NOT NULL REFERENCES catalogs(uuid) ON DELETE CASCADE,
  data BLOB NOT NULL,
  imported_at DATETIME,
  kind TEXT NOT NULL,
  path TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  size_bytes INTEGER NOT NULL,
  uuid TEXT NOT NULL PRIMARY KEY
);
CREATE UNIQUE INDEX catalog_files_unique_version ON catalog_files(catalog_uuid, kind, path, sha256);
CREATE INDEX catalog_files_catalog ON catalog_files(catalog_uuid);

CREATE TABLE artists (
  name TEXT,
  uuid TEXT NOT NULL PRIMARY KEY
);

CREATE TABLE albums (
  artist_uuid TEXT REFERENCES artists(uuid),
  name TEXT,
  uuid TEXT NOT NULL PRIMARY KEY
);
CREATE INDEX albums_artist_uuid ON albums(artist_uuid);

CREATE TABLE tracks (
  added_at DATETIME,
  album_uuid TEXT REFERENCES albums(uuid),
  artist_uuid TEXT REFERENCES artists(uuid),
  bitrate INTEGER,
  bpm_100 INTEGER,
  color TEXT,
  comment TEXT,
  composer_uuid TEXT REFERENCES artists(uuid),
  disc_number INTEGER,
  duration INTEGER,
  file_name TEXT,
  file_path TEXT,
  file_size INTEGER,
  genre TEXT,
  isrc TEXT,
  "key" TEXT CHECK ("key" IS NULL OR "key" IN (
    '1A', '2A', '3A', '4A', '5A', '6A', '7A', '8A', '9A', '10A', '11A', '12A',
    '1B', '2B', '3B', '4B', '5B', '6B', '7B', '8B', '9B', '10B', '11B', '12B'
  )),
  mix_name TEXT,
  original_artist_uuid TEXT REFERENCES artists(uuid),
  play_count INTEGER,
  rating INTEGER,
  record_label TEXT,
  released_at DATETIME,
  remixer_uuid TEXT REFERENCES artists(uuid),
  sample_depth INTEGER,
  sample_rate INTEGER,
  title TEXT,
  track_number INTEGER,
  uuid TEXT NOT NULL PRIMARY KEY,
  year INTEGER
);
CREATE INDEX tracks_album_uuid ON tracks(album_uuid);
CREATE INDEX tracks_artist_uuid ON tracks(artist_uuid);
CREATE INDEX tracks_composer_uuid ON tracks(composer_uuid);
CREATE INDEX tracks_original_artist_uuid ON tracks(original_artist_uuid);
CREATE INDEX tracks_remixer_uuid ON tracks(remixer_uuid);

CREATE TABLE artwork_files (
  data BLOB,
  file_index INTEGER NOT NULL,
  kind TEXT,
  mime TEXT,
  path TEXT,
  provider TEXT,
  sha256 TEXT,
  track_uuid TEXT NOT NULL REFERENCES tracks(uuid) ON DELETE CASCADE,
  PRIMARY KEY (track_uuid, file_index)
);

CREATE TABLE analyses (
  analyzed_at DATETIME,
  audio_path TEXT,
  bpm_100 INTEGER,
  gain REAL,
  "key" TEXT CHECK ("key" IS NULL OR "key" IN (
    '1A', '2A', '3A', '4A', '5A', '6A', '7A', '8A', '9A', '10A', '11A', '12A',
    '1B', '2B', '3B', '4B', '5B', '6B', '7B', '8B', '9B', '10B', '11B', '12B'
  )),
  lufs REAL,
  peak REAL,
  phrase_end_beat INTEGER,
  provider TEXT,
  selected INTEGER NOT NULL DEFAULT 0 CHECK (selected IN (0, 1)),
  track_uuid TEXT NOT NULL REFERENCES tracks(uuid),
  uuid TEXT NOT NULL PRIMARY KEY,
  version TEXT
);
CREATE UNIQUE INDEX analyses_track_selected_unique ON analyses(track_uuid) WHERE selected = 1;
CREATE INDEX analyses_track_provider ON analyses(track_uuid, provider);

CREATE TABLE analysis_files (
  analysis_uuid TEXT NOT NULL REFERENCES analyses(uuid),
  data BLOB,
  kind TEXT NOT NULL,
  path TEXT,
  sha256 TEXT,
  PRIMARY KEY (analysis_uuid, kind)
);

-- Each beat is [beat_number, bpm_100, time_ms, time_us], the ANLZ PQTZ entry plus PQT2's microsecond fraction.
CREATE TABLE beats (
  analysis_uuid TEXT NOT NULL PRIMARY KEY REFERENCES analyses(uuid),
  beats_json TEXT NOT NULL CHECK (json_valid(beats_json) AND json_type(beats_json) = 'array')
);

CREATE TABLE cues (
  analysis_uuid TEXT NOT NULL REFERENCES analyses(uuid),
  color_blue INTEGER,
  color_code INTEGER,
  color_green INTEGER,
  color_id INTEGER,
  color_red INTEGER,
  comment TEXT,
  cue_index INTEGER NOT NULL,
  hot_cue INTEGER,
  kind TEXT,
  list_type INTEGER,
  loop_denominator INTEGER,
  loop_numerator INTEGER,
  loop_time_ms INTEGER,
  source TEXT,
  time_ms INTEGER,
  PRIMARY KEY (analysis_uuid, cue_index)
);

CREATE TABLE phrases (
  analysis_uuid TEXT NOT NULL REFERENCES analyses(uuid),
  beat INTEGER,
  "index" INTEGER,
  kind TEXT,
  kind_code INTEGER,
  mood TEXT,
  mood_code INTEGER,
  phrase_index INTEGER NOT NULL,
  variant_1 INTEGER,
  variant_2 INTEGER,
  variant_3 INTEGER,
  PRIMARY KEY (analysis_uuid, phrase_index)
);

CREATE TABLE vbr_info (
  analysis_uuid TEXT NOT NULL PRIMARY KEY REFERENCES analyses(uuid),
  entries BLOB,
  entry_count INTEGER
);

CREATE TABLE waveforms (
  analysis_uuid TEXT NOT NULL REFERENCES analyses(uuid),
  data BLOB,
  entry_bytes INTEGER,
  entry_count INTEGER,
  kind TEXT,
  rate INTEGER,
  source TEXT,
  waveform_id INTEGER NOT NULL,
  PRIMARY KEY (analysis_uuid, waveform_id)
);

-- A catalog track is one observed source track. Several can resolve to one canonical track.
CREATE TABLE catalog_tracks (
  added_at DATETIME,
  album TEXT,
  album_artist TEXT,
  artist TEXT,
  audio_fingerprint TEXT,
  audio_sha256 TEXT,
  bitrate INTEGER,
  bpm_100 INTEGER,
  catalog_uuid TEXT NOT NULL REFERENCES catalogs(uuid) ON DELETE CASCADE,
  color TEXT,
  comment TEXT,
  composer TEXT,
  disc_number INTEGER,
  duration INTEGER,
  external_ids TEXT CHECK (external_ids IS NULL OR (json_valid(external_ids) AND json_type(external_ids) = 'object')),
  file_name TEXT,
  file_path TEXT,
  file_sha256 TEXT,
  file_size INTEGER,
  file_uri TEXT,
  genre TEXT,
  isrc TEXT,
  "key" TEXT CHECK ("key" IS NULL OR "key" IN (
    '1A', '2A', '3A', '4A', '5A', '6A', '7A', '8A', '9A', '10A', '11A', '12A',
    '1B', '2B', '3B', '4B', '5B', '6B', '7B', '8B', '9B', '10B', '11B', '12B'
  )),
  mix_name TEXT,
  observed_at DATETIME,
  original_artist TEXT,
  play_count INTEGER,
  provider TEXT NOT NULL,
  rating INTEGER,
  record_label TEXT,
  released_at DATETIME,
  remixer TEXT,
  sample_depth INTEGER,
  sample_rate INTEGER,
  title TEXT,
  track_number INTEGER,
  track_uuid TEXT NOT NULL REFERENCES tracks(uuid) ON DELETE CASCADE,
  uuid TEXT NOT NULL PRIMARY KEY,
  year INTEGER
);
CREATE INDEX catalog_tracks_catalog ON catalog_tracks(catalog_uuid);
CREATE INDEX catalog_tracks_track ON catalog_tracks(track_uuid);
CREATE UNIQUE INDEX catalog_tracks_catalog_uuid_unique ON catalog_tracks(catalog_uuid, uuid);
CREATE INDEX catalog_tracks_file_uri ON catalog_tracks(catalog_uuid, provider, file_uri) WHERE file_uri IS NOT NULL;
CREATE INDEX catalog_tracks_audio_fingerprint ON catalog_tracks(audio_fingerprint) WHERE audio_fingerprint IS NOT NULL AND audio_fingerprint <> '';
CREATE INDEX catalog_tracks_audio_sha256 ON catalog_tracks(audio_sha256) WHERE audio_sha256 IS NOT NULL AND audio_sha256 <> '';
CREATE INDEX catalog_tracks_file_sha256 ON catalog_tracks(file_sha256) WHERE file_sha256 IS NOT NULL AND file_sha256 <> '';
CREATE INDEX catalog_tracks_isrc ON catalog_tracks(isrc) WHERE isrc IS NOT NULL AND isrc <> '';

CREATE TABLE catalog_playlists (
  catalog_uuid TEXT NOT NULL REFERENCES catalogs(uuid) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('folder', 'playlist')),
  name TEXT NOT NULL,
  parent_uuid TEXT,
  position INTEGER NOT NULL DEFAULT 0,
  uuid TEXT NOT NULL PRIMARY KEY,
  FOREIGN KEY (catalog_uuid, parent_uuid) REFERENCES catalog_playlists(catalog_uuid, uuid) ON DELETE CASCADE
);
CREATE UNIQUE INDEX catalog_playlists_catalog_uuid_unique ON catalog_playlists(catalog_uuid, uuid);
CREATE INDEX catalog_playlists_tree ON catalog_playlists(catalog_uuid, parent_uuid, position);

CREATE TABLE catalog_playlist_tracks (
  catalog_track_uuid TEXT NOT NULL,
  catalog_uuid TEXT NOT NULL,
  playlist_uuid TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (playlist_uuid, position),
  FOREIGN KEY (catalog_uuid, playlist_uuid) REFERENCES catalog_playlists(catalog_uuid, uuid) ON DELETE CASCADE,
  FOREIGN KEY (catalog_uuid, catalog_track_uuid) REFERENCES catalog_tracks(catalog_uuid, uuid) ON DELETE RESTRICT
);
CREATE INDEX catalog_playlist_tracks_catalog_track ON catalog_playlist_tracks(catalog_track_uuid);

-- +goose Down
DROP TABLE IF EXISTS catalog_playlist_tracks;
DROP TABLE IF EXISTS catalog_playlists;
DROP TABLE IF EXISTS catalog_tracks;
DROP TABLE IF EXISTS waveforms;
DROP TABLE IF EXISTS vbr_info;
DROP TABLE IF EXISTS phrases;
DROP TABLE IF EXISTS cues;
DROP TABLE IF EXISTS beats;
DROP TABLE IF EXISTS analysis_files;
DROP TABLE IF EXISTS analyses;
DROP TABLE IF EXISTS artwork_files;
DROP TABLE IF EXISTS tracks;
DROP TABLE IF EXISTS albums;
DROP TABLE IF EXISTS artists;
DROP TABLE IF EXISTS catalog_files;
DROP TABLE IF EXISTS catalogs;
PRAGMA user_version = 0;
