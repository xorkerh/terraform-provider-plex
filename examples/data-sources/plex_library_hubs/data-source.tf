# Every row of the Movies library, hidden ones included, to find the ids.
data "plex_library_hubs" "movies" {
  library_id = plex_library.movies.id
}

output "movie_rows" {
  value = { for r in data.plex_library_hubs.movies.rows : r.id => r.title if r.id != null }
}
