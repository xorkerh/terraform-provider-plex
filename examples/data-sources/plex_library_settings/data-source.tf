# Every setting the Movies library has, with its value and choices.
data "plex_library_settings" "movies" {
  library_id = plex_library.movies.id
}

output "movie_library_settings" {
  value = { for s in data.plex_library_settings.movies.settings : s.name => s.value }
}
