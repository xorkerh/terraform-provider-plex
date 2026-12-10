# Import with the item's rating key, a colon, then the setting names to
# manage. Removing an imported setting later sets Plex's default, since an
# import can't know what it was before.
terraform import plex_item_settings.show 12345:showOrdering,episodeSort
