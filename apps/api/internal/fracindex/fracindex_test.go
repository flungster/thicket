package fracindex

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The table vectors are the published test suite of rocicorp/fracdex
// (CC0-1.0); the package must be byte-compatible with it.
func TestKeyBetween(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b, want string
	}{
		{"", "", "a0"},
		{"", "a0", "Zz"},
		{"", "Zz", "Zy"},
		{"a0", "", "a1"},
		{"a1", "", "a2"},
		{"a0", "a1", "a0V"},
		{"a1", "a2", "a1V"},
		{"a0V", "a1", "a0l"},
		{"Zz", "a0", "ZzV"},
		{"Zz", "a1", "a0"},
		{"", "Y00", "Xzzz"},
		{"bzz", "", "c000"},
		{"a0", "a0V", "a0G"},
		{"a0", "a0G", "a08"},
		{"b125", "b129", "b127"},
		{"a0", "a1V", "a1"},
		{"Zz", "a01", "a0"},
		{"", "a0V", "a0"},
		{"", "b999", "b99"},
		{"aV", "aV0V", "aV0G"},
		{"", "A000000000000000000000000001", "A000000000000000000000000000V"},
		{"zzzzzzzzzzzzzzzzzzzzzzzzzzy", "", "zzzzzzzzzzzzzzzzzzzzzzzzzzz"},
		{"zzzzzzzzzzzzzzzzzzzzzzzzzzz", "", "zzzzzzzzzzzzzzzzzzzzzzzzzzzV"},
	}
	for _, tt := range tests {
		t.Run(tt.a+"/"+tt.b, func(t *testing.T) {
			got, err := KeyBetween(tt.a, tt.b)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestKeyBetweenErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b, wantErr string
	}{
		{"", "A00000000000000000000000000", "invalid order key: A00000000000000000000000000"},
		{"a00", "", "invalid order key: a00"},
		{"a00", "a1", "invalid order key: a00"},
		{"0", "1", "invalid order key head: 0"},
		{"a1", "a0", "a1 >= a0"},
		{"a0", "a0", "a0 >= a0"},
	}
	for _, tt := range tests {
		t.Run(tt.a+"/"+tt.b, func(t *testing.T) {
			got, err := KeyBetween(tt.a, tt.b)
			require.Error(t, err)
			assert.Equal(t, "", got)
			assert.Equal(t, tt.wantErr, err.Error())
		})
	}
}

func TestNKeysBetween(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b string
		n    int
		want string
	}{
		{"", "", 5, "a0 a1 a2 a3 a4"},
		{"a4", "", 10, "a5 a6 a7 a8 a9 aA aB aC aD aE"},
		{"", "a0", 5, "Zv Zw Zx Zy Zz"},
		{"a0", "a2", 20, "a04 a08 a0G a0K a0O a0V a0Z a0d a0l a0t a1 a14 a18 a1G a1O a1V a1Z a1d a1l a1t"},
	}
	for _, tt := range tests {
		t.Run(tt.a+"/"+tt.b, func(t *testing.T) {
			got, err := NKeysBetween(tt.a, tt.b, tt.n)
			require.NoError(t, err)
			assert.Equal(t, tt.want, strings.Join(got, " "))
		})
	}

	t.Run("zero and negative return nothing", func(t *testing.T) {
		got, err := NKeysBetween("", "", 0)
		require.NoError(t, err)
		assert.Empty(t, got)
		got, err = NKeysBetween("", "", -1)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

// TestNKeysBetweenOrdered checks that batch output is strictly increasing and
// stays inside the open interval (a, b).
func TestNKeysBetweenOrdered(t *testing.T) {
	t.Parallel()

	keys, err := NKeysBetween("", "a0", 50)
	require.NoError(t, err)
	require.Len(t, keys, 50)
	for i, k := range keys {
		assert.Less(t, "", k, "key %d must sort after empty", i)
		assert.Less(t, k, "a0", "key %d must sort before b", i)
		if i > 0 {
			assert.Less(t, keys[i-1], k, "keys must be strictly increasing")
		}
	}
}

// FuzzKeyBetween confirms the core invariant a < KeyBetween(a, b) < b under
// byte-wise ordering for arbitrary valid input pairs.
func FuzzKeyBetween(f *testing.F) {
	f.Add("", "")
	f.Add("", "a0")
	f.Add("a0", "")
	f.Add("a0", "a1")
	f.Add("Zz", "a0")
	f.Add("a0V", "a1")
	f.Add("", "zzzzzzzzzzzzzzzzzzzzzzzzzzz")

	f.Fuzz(func(t *testing.T, a, b string) {
		mid, err := KeyBetween(a, b)
		if err != nil {
			return // invalid inputs are allowed to error
		}
		if a != "" {
			assert.Less(t, a, mid, "result must sort after a")
		}
		if b != "" {
			assert.Less(t, mid, b, "result must sort before b")
		}
	})
}
