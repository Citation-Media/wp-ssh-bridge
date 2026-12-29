package app

import "testing"

func TestFilterLinkedUserPreservesAllIDBits(t *testing.T) {
	registry, err := newIdentityRegistry("example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, userID := range []uint64{1<<62 + 1, 1<<63 + 1, ^uint64(0)} {
		for _, kept := range []bool{false, true} {
			user := personIdentity{userID: userID, kept: kept}
			registry.remember("orders", 1, user)
			if got, ok := registry.recall("orders", 1); !ok || got != user {
				t.Fatal("linked user ID or flags changed")
			}
		}
	}
}
