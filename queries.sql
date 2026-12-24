-- name: TrackByPath :one
SELECT t.title, ar.name AS artist, a.uuid AS analysis_uuid, a.bpm_100, a."key", a.phrase_end_beat
FROM catalog_tracks ct
JOIN tracks t ON t.uuid = ct.track_uuid
JOIN analyses a ON a.track_uuid = t.uuid AND a.selected = 1
LEFT JOIN artists ar ON ar.uuid = t.artist_uuid
WHERE ct.file_path = ?
LIMIT 1;

-- name: ThreeBandWaveform :one
SELECT data, entry_bytes, rate FROM waveforms
WHERE analysis_uuid = ? AND kind = 'PWV7'
LIMIT 1;

-- name: BeatsJSON :one
SELECT beats_json FROM beats WHERE analysis_uuid = ?;

-- name: HotCues :many
SELECT hot_cue, time_ms FROM cues
WHERE analysis_uuid = ? AND hot_cue IS NOT NULL AND time_ms IS NOT NULL
ORDER BY time_ms;

-- name: Phrases :many
SELECT beat, kind FROM phrases
WHERE analysis_uuid = ? AND beat IS NOT NULL AND kind IS NOT NULL
ORDER BY beat;

-- name: LibraryTracks :many
SELECT pt.playlist_uuid, ct.uuid AS catalog_track_uuid, ct.catalog_uuid, ct.track_uuid, ct.file_path, t.title, ar.name AS artist,
  a.bpm_100 AS analysis_bpm_100, t.bpm_100, a."key" AS analysis_key, t."key", t.duration,
  (SELECT w.data FROM waveforms w WHERE w.analysis_uuid = a.uuid AND w.kind = 'PWV6' LIMIT 1) AS overview
FROM catalog_tracks ct
JOIN tracks t ON t.uuid = ct.track_uuid
LEFT JOIN artists ar ON ar.uuid = t.artist_uuid
LEFT JOIN analyses a ON a.track_uuid = t.uuid AND a.selected = 1
LEFT JOIN catalog_playlist_tracks pt ON pt.catalog_track_uuid = ct.uuid
LEFT JOIN catalog_playlists p ON p.uuid = pt.playlist_uuid
WHERE ct.file_path IS NOT NULL
ORDER BY p.position, p.name, p.uuid, pt.position, ct.file_path;

-- name: Playlists :many
SELECT uuid, catalog_uuid, name FROM catalog_playlists
WHERE kind = 'playlist'
ORDER BY position, name, uuid;

-- name: PlaylistTracks :many
SELECT catalog_track_uuid FROM catalog_playlist_tracks
WHERE playlist_uuid = ?
ORDER BY position;

-- name: PlaylistFiles :many
SELECT ct.file_path FROM catalog_playlist_tracks pt
JOIN catalog_tracks ct ON ct.uuid = pt.catalog_track_uuid
WHERE pt.playlist_uuid = ? AND ct.file_path IS NOT NULL
ORDER BY pt.position;

-- name: PlaylistCatalog :one
SELECT catalog_uuid FROM catalog_playlists WHERE uuid = ?;

-- name: ClearPlaylist :exec
DELETE FROM catalog_playlist_tracks WHERE playlist_uuid = ?;

-- name: AddPlaylistTrack :exec
INSERT INTO catalog_playlist_tracks (catalog_track_uuid, catalog_uuid, playlist_uuid, position)
VALUES (?, ?, ?, ?);

-- ! A playlist can only hold tracks of its own catalog, so a new one goes where the tracks are.
-- name: LargestCatalog :one
SELECT catalog_uuid FROM catalog_tracks
WHERE file_path IS NOT NULL
GROUP BY catalog_uuid
ORDER BY count(*) DESC, catalog_uuid
LIMIT 1;

-- name: AddPlaylist :exec
INSERT INTO catalog_playlists (uuid, catalog_uuid, kind, name, position)
SELECT sqlc.arg(uuid), sqlc.arg(catalog_uuid), 'playlist', sqlc.arg(name), coalesce(max(position), 0) + 1
FROM catalog_playlists WHERE catalog_uuid = sqlc.arg(catalog_uuid);
