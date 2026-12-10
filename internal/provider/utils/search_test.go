package utils

import (
	"slices"
	"testing"
)

func TestSearchRank(t *testing.T) {
	for _, tc := range []struct {
		name, term string
		want       int
	}{
		{"Admin", "Admin", SearchRankExact},
		{"admin", "Admin", SearchRankCaseInsensitive},
		{"ADMIN", "admin", SearchRankCaseInsensitive},
		{"AdministratorAccess", "admin", SearchRankPartial},
		{"db-admin-ro", "ADMIN", SearchRankPartial},
		{"Reader", "admin", SearchRankNone},
		{"", "admin", SearchRankNone},
	} {
		if got := SearchRank(tc.name, tc.term); got != tc.want {
			t.Errorf("SearchRank(%q, %q) = %d, want %d", tc.name, tc.term, got, tc.want)
		}
	}
}

func TestSearchByName(t *testing.T) {
	type item struct{ Name string }
	nameOf := func(it item) string { return it.Name }

	// Input is in API order (by ID).
	in := []item{
		{"db-admin-ro"},
		{"Reader"},
		{"admin"},
		{"Admin"},
		{"AdministratorAccess"},
		{"ADMIN"},
	}

	var got []string
	for _, it := range SearchByName(in, "Admin", nameOf) {
		got = append(got, it.Name)
	}

	// Exact, then case-insensitive, then partial; ties keep input order.
	want := []string{"Admin", "admin", "ADMIN", "db-admin-ro", "AdministratorAccess"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if out := SearchByName(in, "nothing", nameOf); len(out) != 0 {
		t.Fatalf("expected no matches, got %d", len(out))
	}
	if out := SearchByName(in, "", nameOf); len(out) != len(in) {
		t.Fatalf("empty term: got %d items, want %d", len(out), len(in))
	}
}

// API search results get the local search order, and nothing is dropped.
func TestSortBySearchRank(t *testing.T) {
	type item struct{ ID, Name string }
	items := []item{
		{"4", "db-admin-ro"},
		{"3", "Admin"},
		{"9", "something the API matched otherwise"},
		{"2", "admin"},
		{"1", "AdministratorAccess"},
		{"5", "Admin"},
	}
	SortBySearchRank(items, "Admin", func(it item) string { return it.Name }, func(it item) string { return it.ID })

	var got []string
	for _, it := range items {
		got = append(got, it.ID)
	}
	// exact (3, 5), case-insensitive (2), partial (1, 4), no match (9)
	want := []string{"3", "5", "2", "1", "4", "9"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
