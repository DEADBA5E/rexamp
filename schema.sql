-- ! Only for sqlc: the one CDB table that queries.sql touches. CDB creates and checks the real one.
CREATE TABLE catalog_playlist_tracks (
  catalog_track_uuid TEXT NOT NULL,
  catalog_uuid TEXT NOT NULL,
  playlist_uuid TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (playlist_uuid, position)
);
