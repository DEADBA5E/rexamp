-- ! Everything else comes from the CDB module, which has no query to empty a playlist.
-- name: ClearPlaylist :exec
DELETE FROM catalog_playlist_tracks WHERE playlist_uuid = ?;
