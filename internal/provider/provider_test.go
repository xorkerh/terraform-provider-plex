// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// Acceptance tests run against a real (throwaway!) Plex server:
//
//	TF_ACC=1 PLEX_URL=http://... PLEX_TOKEN=... go test ./internal/provider -v
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"plex": providerserver.NewProtocol6WithError(New("test")()),
}

func testAccPreCheck(t *testing.T) {
	for _, v := range []string{"PLEX_URL", "PLEX_TOKEN"} {
		if os.Getenv(v) == "" {
			t.Fatalf("%s must be set for acceptance tests (point it at a TEST server, never production)", v)
		}
	}
}
