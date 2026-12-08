data "plex_libraries" "all" {}

# Every library's name and folders
output "libraries" {
  value = { for l in data.plex_libraries.all.libraries : l.title => l.locations }
}
