// SPDX-License-Identifier: MPL-2.0

package provider

import "testing"

func TestRenameKeys(t *testing.T) {
	got, err := renameKeys([]byte(`{"id":"3","name":"Movies","locations":["/a"]}`), map[string]string{"name": "title"})
	if err != nil || string(got) != `{"id":"3","locations":["/a"],"title":"Movies"}` {
		t.Fatalf("got %s, %v", got, err)
	}
	// Already-new state passes through untouched.
	got, _ = renameKeys([]byte(`{"title":"Movies"}`), map[string]string{"name": "title"})
	if string(got) != `{"title":"Movies"}` {
		t.Fatalf("got %s", got)
	}
}
