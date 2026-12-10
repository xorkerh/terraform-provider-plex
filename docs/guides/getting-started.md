---
page_title: "Getting started: bring your Plex server under Terraform"
subcategory: ""
description: |-
  Install the provider, adopt the libraries, shares and collections you already have, then manage them as code.
---

# Getting started

This provider manages a Plex Media Server as code: its libraries, who it's
shared with and what they can see, server settings, collections, playlists,
labels and webhooks. Every change shows up in `terraform plan` before it
happens, so you can review it first.

**What it isn't:** a metadata or artwork manager. If you want hundreds of
automatic collections built from lists, or poster overlays, use
[Kometa](https://kometa.wiki/). The two work side by side: let Terraform own
the server and its shares, and let Kometa own whatever collections it builds.
Just don't manage the same collection with both.

## 1. Install

You need Terraform 1.5 or newer (for `import` blocks).

```terraform
terraform {
  required_providers {
    plex = { source = "xorkerh/plex", version = "~> 1.0" }
  }
}

provider "plex" {
  url = "http://192.168.1.10:32400" # your server, as your browser reaches it on your network
}
```

The provider also needs a Plex token. Find yours with Plex's guide,
[Finding an authentication token](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/),
and put it in the environment rather than in a `.tf` file:

```sh
export PLEX_TOKEN=...   # treat it like your Plex password
terraform init
```

Use the **server owner's** token. Shares and server settings belong to the owner,
so another account's token can't read them.

## 2. Look before you touch

Data sources only read. Start with one to check the connection and see what
you have:

```terraform
data "plex_libraries" "all" {}
data "plex_shared_users" "all" {}

output "libraries" {
  value = { for l in data.plex_libraries.all.libraries : l.id => l.title }
}

output "shares" {
  value     = { for s in data.plex_shared_users.all.shares : s.id => s.username }
  sensitive = true # usernames are personal; see them with: terraform output shares
}
```

Run `terraform apply`. Nothing changes on your server: data sources only fill
in the outputs. The ids are what you need for the next step.

## 3. Adopt what you already have

You almost certainly have libraries and shares already. Don't recreate them:
**import** them, and let Terraform write the starting config for you.

Make an `imports.tf` with one block per thing you want to manage, using the ids
from step 2:

```terraform
import {
  to = plex_library.movies
  id = "1"
}

import {
  to = plex_shared_user.alex
  id = "12345678" # the share id from plex_shared_users
}

import {
  to = plex_collection.favorites
  id = "4321" # the number after key=%2Flibrary%2Fcollections%2F in the Plex web app's address bar
}
```

Then have Terraform write the matching resources:

```sh
terraform plan -generate-config-out=generated.tf
```

Open `generated.tf` and look it over. Three things need you:

- **Shares:** `username` comes out as `null # sensitive`, because Terraform won't
  write a sensitive value into a file. Replace it with the person's Plex
  **username** (not their email), as listed by `plex_shared_users`.
- **Tidy up:** lines set to `null` can be deleted. Item ids in collections can be
  swapped for lookups by title (see the recipes below), so the config reads like
  what it means.
- **Protect your libraries:** destroying a `plex_library` deletes the library from
  Plex, with all its watch history and metadata. Your media files stay on disk,
  but rebuilding everything else hurts. Add this to each library:

  ```terraform
  lifecycle {
    prevent_destroy = true
  }
  ```

Now plan again. It should say only **"N to import, 0 to add, 0 to change, 0 to
destroy"**. If something shows a change, the config doesn't match the server
yet: fix the config, not the server. Then:

```sh
terraform apply   # records the imports in state; changes nothing on the server
terraform plan    # "No changes." You're done adopting.
```

Delete `imports.tf` afterwards, or keep it as a record. Once applied it does nothing.

From now on, make changes in the `.tf` files and apply them. A change made by
hand in Plex shows up in the next plan, and applying puts it back the way the
config says.

## 4. Recipes

### Share a library with a friend

```terraform
resource "plex_shared_user" "alex" {
  username    = "alex_example"
  library_ids = [plex_library.movies.id, plex_library.tv.id]
}
```

Use `all_libraries = true` instead to share everything, including libraries
you add later.

### Keep a kid's share to kid-friendly titles

Label what you want hidden, then exclude the label:

```terraform
data "plex_item" "scary_movie" {
  library_id = plex_library.movies.id
  title      = "Example Scary Movie"
}

resource "plex_item_labels" "scary_movie" {
  item_id = data.plex_item.scary_movie.id
  labels  = ["scary"]
}

resource "plex_shared_user" "kid" {
  username     = "kid_example"
  library_ids  = [plex_library.movies.id]
  movie_filter = { allowed_ratings = ["G", "PG"], excluded_labels = ["scary"] }
}
```

### A series in story order

`ordered_items` keeps the order you list, not release order:

```terraform
locals {
  saga = ["Example Prequel", "Example One", "Example Two"]
}

data "plex_item" "saga" {
  for_each   = toset(local.saga)
  library_id = plex_library.movies.id
  title      = each.key
}

resource "plex_collection" "saga" {
  library_id    = plex_library.movies.id
  title         = "The Example Saga"
  ordered_items = [for t in local.saga : data.plex_item.saga[t].id]
}
```

`plex_item` matches the whole title exactly, so a renamed or missing movie
fails the plan instead of quietly dropping out of the collection.

### A collection that keeps itself up to date

```terraform
resource "plex_collection" "unwatched_4k" {
  library_id = plex_library.movies.id
  title      = "Unwatched 4K"
  filter     = "unwatched=1&resolution=4k"
}
```

Plex refills a smart collection as you watch and add things. That isn't drift,
so it never shows in a plan.

### A collection on your Home screen

A library's rows (Plex's "Manage Recommendations" screen) belong to the
library, so **everyone you share it with sees the same rows in the same
order**. Only `shared_home` is just for them. `plex_library_hubs` hides
every row you don't list, so adopt the rows you have first. Then your
first plan changes nothing anyone can see:

```terraform
import {
  to = plex_library_hubs.movies
  id = plex_library.movies.id
}
```

```sh
terraform plan -generate-config-out=hubs.tf   # writes today's rows; the plan shows no changes
```

Then add your collection and flip only `home` on it. That changes your own
Home screen and nobody else's:

```terraform
resource "plex_library_hubs" "movies" {
  library_id = plex_library.movies.id
  rows = [
    # ...the rows the import wrote, unchanged...
    { collection_id = plex_collection.saga.id, recommended = false, home = true },
  ]
}
```

`recommended = false` keeps it out of the library's Recommended tab, which
your friends share. Set `shared_home = true` to put it on their Home screens
too. The `plex_library_hubs` data source lists every row id, hidden ones
included. Destroying the resource puts the library back to Plex's defaults.

## When something looks wrong

- **A plan wants to change something you didn't touch:** someone (maybe you)
  changed it in Plex. The plan shows what the server has now. Either apply to
  put it back, or copy the new value into your config to keep it.
- **A plan wants to *replace* a share or library:** read why before applying.
  Replacing a share means re-inviting the person. Replacing a library means
  rebuilding its metadata.
- **401 Unauthorized:** the token is wrong or was revoked (signing out of all
  devices revokes tokens). Get a new one.
