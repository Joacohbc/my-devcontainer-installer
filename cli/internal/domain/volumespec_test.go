package domain

import "testing"

func TestValidateVolumeSpecs(t *testing.T) {
	cases := []struct {
		name    string
		specs   []string
		wantErr bool
	}{
		{"none", nil, false},
		{"named volume", []string{"myvol:/data"}, false},
		{"relative bind", []string{"./cache:/cache"}, false},
		{"absolute bind", []string{"/srv/data:/data"}, false},
		{"home bind", []string{"~/notes:/notes"}, false},
		{"read-only mode", []string{"myvol:/data:ro"}, false},
		{"anonymous volume", []string{"/data"}, false},
		{"several", []string{"myvol:/data", "./cache:/cache:rw"}, false},
		{"braced variable source", []string{"${PWD}/x:/x"}, false},
		{"variable source", []string{"$HOME/data:/data"}, false},
		{"empty spec", []string{""}, true},
		{"relative target", []string{"myvol:data"}, true},
		{"empty source", []string{":/data"}, true},
		{"bad named volume", []string{"my vol:/data"}, true},
		{"unknown mode", []string{"myvol:/data:rx"}, true},
		{"too many fields", []string{"a:/b:ro:extra"}, true},
		{"bare name", []string{"myvol"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateVolumeSpecs(tc.specs)
			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateVolumeSpecs(%q) error = %v, wantErr %v", tc.specs, err, tc.wantErr)
			}
		})
	}
}

func TestParseVolumeSpec(t *testing.T) {
	cases := []struct {
		spec string
		want VolumeMount
	}{
		{"myvol:/data", VolumeMount{Kind: VolumeNamed, Source: "myvol", Target: "/data"}},
		{"./cache:/cache:ro", VolumeMount{Kind: VolumeBind, Source: "./cache", Target: "/cache", Mode: "ro"}},
		{"/data", VolumeMount{Kind: VolumeAnonymous, Target: "/data"}},
	}
	for _, tc := range cases {
		got, err := ParseVolumeSpec(tc.spec)
		if err != nil || got != tc.want {
			t.Errorf("ParseVolumeSpec(%q) = %+v, %v; want %+v", tc.spec, got, err, tc.want)
		}
	}
	if _, err := ParseVolumeSpec("myvol:data"); err == nil {
		t.Error("ParseVolumeSpec accepted a relative target")
	}
}
