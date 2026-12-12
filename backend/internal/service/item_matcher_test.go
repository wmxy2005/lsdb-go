package service

import (
	"reflect"
	"testing"

	"lsdb-go/backend/internal/repository"
)

func TestItemMatcherReleaseCodesAndCategoryRanking(t *testing.T) {
	items := []repository.MatchItem{
		{ID: 1, Name: "032026_01", Category: "10musume"},
		{ID: 2, Name: "10musume-032026-01", Category: "tag"},
		{ID: 3, Name: "carib-032026-01", Category: "caribbeancom"},
		{ID: 4, Name: "032026_01", Category: "other"},
		{ID: 5, Name: "032026_010", Category: "10musume"},
		{ID: 6, Name: "071926-001", Category: "caribbeancom"},
		{ID: 7, Name: "1pondo-092226_001", Category: "1pondo"},
		{ID: 8, Name: "pacopacomama-100326_100", Category: "pacopacomama"},
		{ID: 9, Name: "ABP-123", Category: "s1"},
		{ID: 10, Name: "1234567", Category: "fc2"},
		{ID: 11, Name: "heyzo-1044", Category: "heyzo"},
		{ID: 12, Name: "Sky Blue", Category: "landscape"},
		{ID: 13, Name: "my-film", Category: "tag"},
	}
	m := newItemMatcher(items)
	for _, tc := range []struct {
		folder string
		want   []int64
	}{
		{"032026_01-10MU", []int64{1, 2, 4}},
		{"071926-001-CARIB", []int64{6}},
		{"092226_001-1PON", []int64{7}},
		{"100326_100-PACO", []int64{8}},
		{"abp_123 Movie", []int64{9}},
		{"abp-1234", []int64{}},
		{"FC2-PPV-1234567", []int64{10}},
		{"HEYZO-HD-1044 Sample", []int64{11}},
		{"Sky-Blue extra", []int64{12}},
		{"my_film", []int64{13}},
		{"unknown-folder", []int64{}},
	} {
		got := []int64{}
		for _, candidate := range m.Candidates(tc.folder) {
			got = append(got, candidate.ID)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v want %v", tc.folder, got, tc.want)
		}
	}
	candidates := m.Candidates("032026_01-10MU")
	if !candidates[0].CategoryMatched || candidates[1].CategoryMatched {
		t.Fatal("category must improve ranking without excluding generic categories")
	}
	if categoryNamespace("10musume-avi") != "10musume" {
		t.Fatal("AVI studio suffix was not normalized")
	}
}
