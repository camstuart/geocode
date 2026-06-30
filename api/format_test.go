package main

import "testing"

func TestFormatAddress(t *testing.T) {
	tests := []struct {
		name string
		in   Address
		want string
	}{
		{
			name: "deduplicates overlapping locality levels (the Sydney case)",
			in: Address{
				HouseNumber:   "2",
				Road:          "Macquarie Street",
				Neighbourhood: "Quay Quarter",
				Suburb:        "Sydney",
				Borough:       "Sydney CBD", // dropped: not postal
				City:          "Sydney",     // dropped: duplicate of suburb
				State:         "New South Wales",
				Postcode:      "2000",
				Country:       "Australia", // dropped from the string by design
				CountryCode:   "au",
			},
			want: "2, Macquarie Street, Quay Quarter, Sydney, New South Wales, 2000",
		},
		{
			name: "distinct suburb and city are both kept",
			in: Address{
				HouseNumber: "1",
				Road:        "Campbell Parade",
				Suburb:      "Bondi Beach",
				City:        "Sydney",
				State:       "New South Wales",
				Postcode:    "2026",
			},
			want: "1, Campbell Parade, Bondi Beach, Sydney, New South Wales, 2026",
		},
		{
			name: "town used when city is absent",
			in: Address{
				Road:     "Main Street",
				Town:     "Katoomba",
				State:    "New South Wales",
				Postcode: "2780",
			},
			want: "Main Street, Katoomba, New South Wales, 2780",
		},
		{
			name: "case-insensitive duplicate is removed",
			in: Address{
				Suburb: "Sydney",
				City:   "SYDNEY",
				State:  "New South Wales",
			},
			want: "Sydney, New South Wales",
		},
		{
			name: "empty address yields empty string",
			in:   Address{},
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatAddress(tc.in); got != tc.want {
				t.Errorf("formatAddress()\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}
