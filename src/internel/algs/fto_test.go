package algs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/guojia99/cubing-pro/src/internel/database/model/formula"
	"github.com/guojia99/cubing-pro/src/internel/testutil"
)

func TestFTOCases(t *testing.T) {
	static, err := loadStatic(filepath.Join("..", "..", "..", "build", "Alg-Trainers"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int{"FTO LP": {2, 4, 3, 2}, "FTO L2C": {13}}
	for _, class := range static["fto"].ClassList {
		if _, ok := want[class.Name]; !ok {
			continue
		}
		if len(class.Sets) != 1 {
			t.Fatalf("%s has %d sets", class.Name, len(class.Sets))
		}
		var counts []int
		seen := make(map[string]bool)
		for _, group := range class.Sets[0].AlgorithmGroups {
			counts = append(counts, len(group.Algorithms))
			for _, item := range group.Algorithms {
				if len(item.Algs) != 1 || item.Algs[0] == "" || len(item.Scrambles) != 1 || item.Scrambles[0] == "" || seen[item.Scrambles[0]] {
					t.Fatalf("missing moves or duplicate setup in %s", item.Name)
				}
				seen[item.Scrambles[0]] = true
			}
		}
		if !reflect.DeepEqual(counts, want[class.Name]) {
			t.Fatalf("%s group counts = %v", class.Name, counts)
		}
		delete(want, class.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing FTO classes: %v", want)
	}
}

func TestFTOUpgradePreservesExistingCatalog(t *testing.T) {
	db := testutil.OpenMySQL(t)
	if err := db.AutoMigrate(&formula.FormulaCatalogImport{}, &formula.FormulaClass{}, &formula.FormulaSet{}, &formula.FormulaGroup{}, &formula.FormulaCase{}, &formula.FormulaSolution{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&formula.FormulaCatalogImport{ID: 1, Complete: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&formula.FormulaClass{ID: "original", Cube: "fto", Name: "FTO TCP", Position: 15}).Error; err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	trainers := filepath.Join(root, "Alg-Trainers")
	library := filepath.Join(root, "Algs")
	if err := os.Mkdir(trainers, 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", trainers} {
		if err := InitCatalog(db, path); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Model(&formula.FormulaClass{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("unexpected import without a catalog: %d, %v", count, err)
	}

	// Only ship the new classes. A full reimport would need all the other sets.
	source := filepath.Join("..", "..", "..", "build", "Algs")
	fto := filepath.Join(library, "algs", "fto")
	copySet := func(slug string) {
		t.Helper()
		if err := os.CopyFS(filepath.Join(fto, slug), os.DirFS(filepath.Join(source, "algs", "fto", slug))); err != nil {
			t.Fatal(err)
		}
	}
	copySet("lp")
	manifest, err := os.ReadFile(filepath.Join(source, "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(library, "catalog.json"), manifest, 0644); err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, trainers); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing L2C files to stop the upgrade, got %v", err)
	}
	if err := db.Model(&formula.FormulaClass{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("partial catalog imported: %d, %v", count, err)
	}
	copySet("l2c")
	info := filepath.Join(fto, "lp", "algs_info.json")
	data, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(info, bytes.Replace(data, []byte("LP 01"), []byte("Local LP 01"), 1), 0644); err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, trainers); err != nil {
		t.Fatal(err)
	}
	var rows []formula.FormulaClass
	if err := db.Order("position").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].ID != "original" || rows[1].Name != "FTO LP" || rows[1].Position != 16 || rows[2].Name != "FTO L2C" || rows[2].Position != 17 {
		t.Fatalf("unexpected FTO upgrade: %+v", rows)
	}
	before, err := ReadClass(db, "fto", "FTO LP")
	if err != nil {
		t.Fatal(err)
	}
	first := &before.Sets[0].AlgorithmGroups[0].Algorithms[0]
	if first.Name != "Local LP 01" {
		t.Fatalf("expected the configured catalog, got %q", first.Name)
	}
	first.Algs[0] = "R B' R' B"
	if err := db.Model(&formula.FormulaSolution{}).Where("id = ?", *first.SolutionIDs[0]).Update("moves", first.Algs[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&rows[2]).Update("name", "Edited L2C").Error; err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fto, filepath.Join(root, "removed")); err != nil {
		t.Fatal(err)
	}
	if err := InitCatalog(db, trainers); err != nil {
		t.Fatal(err)
	}
	after, err := ReadClass(db, "fto", "FTO LP")
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("restarting changed the edited LP catalog: %v", err)
	}
}
