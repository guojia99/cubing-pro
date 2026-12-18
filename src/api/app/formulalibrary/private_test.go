package formulalibrary

import (
	"encoding/json"
	"errors"
	model "github.com/guojia99/cubing-pro/src/internel/database/model/formulalibrary"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"gorm.io/gorm"
	"testing"
)

func TestConcurrentLastBytes(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&user.User{}); err != nil {
		t.Fatal(err)
	}
	owner := user.User{Name: "test", LoginID: "Test", CubeID: "test"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	doc := document{Formula: Formula{Title: "并发", Cube: "333", Solutions: []string{"R"}, Tags: []string{}}}
	raw, _ := json.Marshal(doc)
	if err := db.Create(&model.FormulaQuota{UserID: owner.ID, LimitBytes: int64(len(raw))}).Error; err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, id := range []string{"first", "second"} {
		go func() {
			results <- db.Transaction(func(tx *gorm.DB) error { _, err := change(tx, owner.ID, id, "", &doc); return err })
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, errQuota) || b == nil && errors.Is(a, errQuota)) {
		t.Fatalf("expected exactly one successful write: %v %v", a, b)
	}
}
