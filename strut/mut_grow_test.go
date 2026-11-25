package strut

import (
	"slices"
	"strings"
	"testing"
)

// A pooled Mutable arrives with spare capacity; growing it must still leave
// room for what is appended.
func TestExtendStringsJoinGrowsPooledBuffer(t *testing.T) {
	t.Parallel()

	for _, size := range []int{1, 3, 4, 5, 9, 64} {
		words := slices.Repeat([]string{strings.Repeat("x", size)}, 50)
		want := strings.Join(words, ", ")
		for range 8 {
			seed := MakeMutable(size)
			seed.PushString("seed")
			seed.Release()
			if got := JOIN.With(", ").StringSeq(slices.Values(words)); got != want {
				t.Fatalf("size %d: StringSeq = %q, want %q", size, got, want)
			}
		}
	}
}

func TestCopyExtendReservesTarget(t *testing.T) {
	t.Parallel()

	m := Mutable("abcd")
	m.copyExtendString("efghijkl")
	if string(m) != "abcdefghijkl" {
		t.Errorf("copyExtendString = %q", m)
	}
	m = Mutable("abcd")
	m.copyExtend([]byte("efghijkl"))
	if string(m) != "abcdefghijkl" {
		t.Errorf("copyExtend = %q", m)
	}
	m = make(Mutable, 4, 8)
	copy(m, "abcd")
	m.copyExtendString("efghijklmnopqrstu")
	if string(m) != "abcdefghijklmnopqrstu" {
		t.Errorf("copyExtendString over capacity = %q", m)
	}
}
