package core

import (
	"sync"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// The local app's server builds characters for concurrent requests, each adding the items it brings
// (addToDatabase) while others look items up. With plain shared maps this crashed the whole server
// ("fatal error: concurrent map writes").
func TestDatabaseConcurrentAddAndLookup(t *testing.T) {
	const writers = 8
	const idsPerWriter = 200
	const baseID = 900000 // above every real item, gem and enchant ID

	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(2)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < idsPerWriter; i++ {
				id := int32(baseID + w*idsPerWriter + i)
				addToDatabase(&proto.SimDatabase{
					Items:    []*proto.SimItem{{Id: id, Name: "test item"}},
					Gems:     []*proto.SimGem{{Id: id, Name: "test gem"}},
					Enchants: []*proto.SimEnchant{{EffectId: id}},
				})
			}
		}(w)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < idsPerWriter; i++ {
				id := int32(baseID + w*idsPerWriter + i)
				_ = ItemsByID()[id]
				_ = GemsByID()[id]
				_ = EnchantsByEffectID()[id]
				for range GemsByID() {
					break
				}
			}
		}(w)
	}
	wg.Wait()

	for w := 0; w < writers; w++ {
		for i := 0; i < idsPerWriter; i++ {
			id := int32(baseID + w*idsPerWriter + i)
			if _, ok := ItemsByID()[id]; !ok {
				t.Fatalf("item %d was lost", id)
			}
			if _, ok := GemsByID()[id]; !ok {
				t.Fatalf("gem %d was lost", id)
			}
			if _, ok := EnchantsByEffectID()[id]; !ok {
				t.Fatalf("enchant %d was lost", id)
			}
		}
	}
}
