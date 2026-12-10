# Import by the item's rating key. This takes over every locked kind of tag
# the item has. Removing the resource later unlocks them and refreshes the
# item, since an import can't know what they were before.
terraform import plex_item_tags.movie 12345
