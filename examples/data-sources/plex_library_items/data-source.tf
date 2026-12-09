# Everything in the Movies library, with the ids plex_collection takes.
data "plex_library_items" "movies" {
  library_id = plex_library.movies.id
}

output "movie_ids" {
  value = { for m in data.plex_library_items.movies.items : m.title => m.id }
}
