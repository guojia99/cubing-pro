package formulalibrary

import (
	model "github.com/guojia99/cubing-pro/src/internel/database/model/formulalibrary"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
	"gorm.io/gorm"
	"testing"
)

func TestAccountLifecycle(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&user.User{}); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"first", "second"} {
		id := uint(i + 1)
		for _, m := range []any{&user.User{Name: name, LoginID: name, CubeID: name}, &model.PrivateFormula{ID: "identical-key", OwnerID: id, Content: name, Bytes: 10}, &model.FormulaQuota{UserID: id, LimitBytes: 11}, &model.FormulaVote{UserID: id, PublicationID: "same"}, &model.FormulaFavorite{UserID: id, PublicationID: "same", Snapshot: "{}"}} {
			if err := db.Create(m).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return model.Merge(tx, 1, 2) }); err != nil {
		t.Fatal(err)
	}
	if u, err := measure(db, 1); err != nil || u.Used != 20 || u.Remaining != 0 || u.Total != 11 {
		t.Fatal(u, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return model.Purge(tx, 1) }); err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{&model.PrivateFormula{}, &model.FormulaQuota{}, &model.FormulaVote{}, &model.FormulaFavorite{}} {
		var n int64
		if err := db.Model(m).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("%T %d %v", m, n, err)
		}
	}
}
