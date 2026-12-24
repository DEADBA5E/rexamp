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
SELECT p.uuid AS playlist_uuid, p.name AS playlist, ct.track_uuid, ct.file_path, t.title, ar.name AS artist,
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
