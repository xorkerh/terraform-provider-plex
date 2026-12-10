# Import by the item's rating key. This takes over every poster,
# background or theme that's an upload. Removing the resource later picks
# Plex's own first choice, since an import can't know what came before.
terraform import plex_item_art.show 12345
