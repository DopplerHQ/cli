/*
Copyright © 2026 Doppler <support@doppler.com>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package models

import "testing"

func TestFileVersionOptionsParseRoundsBounds(t *testing.T) {
	cases := []struct {
		name       string
		version    int
		ciphertext string
		wantErr    bool
		wantRounds int
	}{
		{"v3 valid legacy", 3, "hex:50000:aabb-ccdd-eeff", false, 50000},
		{"v4 valid current", 4, "4:base64:500000:salt-iv-data", false, 500000},
		{"v3 negative", 3, "hex:-1:aabb-ccdd-eeff", true, 0},
		{"v4 negative", 4, "4:base64:-100:salt-iv-data", true, 0},
		{"v3 zero", 3, "hex:0:aabb-ccdd-eeff", true, 0},
		{"v4 zero", 4, "4:base64:0:salt-iv-data", true, 0},
		{"v3 excessive", 3, "hex:2147483647:aabb-ccdd-eeff", true, 0},
		{"v4 excessive", 4, "4:base64:2147483647:salt-iv-data", true, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := FileVersions[tc.version]
			got, err := opts.Parse(tc.ciphertext)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Parse(%q) succeeded with NumRounds=%d, expected error", tc.ciphertext, got.NumRounds)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) returned unexpected error: %v", tc.ciphertext, err)
			}
			if got.NumRounds != tc.wantRounds {
				t.Fatalf("Parse(%q) got NumRounds=%d, want %d", tc.ciphertext, got.NumRounds, tc.wantRounds)
			}
		})
	}
}
