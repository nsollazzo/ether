package plugins

import (
	"slices"
	"testing"
)

func TestValidateSetupAdapterPairing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pairing SetupPairing
		want    string
	}{
		{name: "adapter", pairing: SetupPairing{Adapter: "reader"}},
		{name: "unknown", pairing: SetupPairing{Adapter: "other"}, want: "ether.contributes.setup.steps[0].pairing.adapter"},
		{name: "no paths", pairing: SetupPairing{Adapter: "plain"}, want: "ether.contributes.setup.steps[0].pairing.adapter"},
		{name: "mixed", pairing: SetupPairing{Adapter: "reader", Start: "/ether/v1/setup/connect/start"}, want: "ether.contributes.setup.steps[0].pairing"},
		{name: "plugin routes", pairing: SetupPairing{Start: "/ether/v1/setup/connect/start", Poll: "/ether/v1/setup/connect/poll"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := EtherBlock{
				Contributes: Contributes{
					FrontendAdapters: []FrontendAdapterMeta{
						{Key: "reader", Auth: "ether_token", PairingPaths: []string{"/pair"}},
						{Key: "plain", Auth: "ether_token"},
					},
					Setup: &SetupMeta{Steps: []SetupStep{{Key: "connect", Label: "Connect a device", Pairing: &tc.pairing}}},
				},
			}
			var fields []string
			validateSetup(&e, func(field, _ string) { fields = append(fields, field) }, func(string, string, int) {})
			if tc.want == "" && len(fields) != 0 || tc.want != "" && !slices.Contains(fields, tc.want) {
				t.Fatalf("validation fields = %v, want %q", fields, tc.want)
			}
		})
	}
}
