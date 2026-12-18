package formulalibrary

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	model "github.com/guojia99/cubing-pro/src/internel/database/model/formulalibrary"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type publicItem struct {
	model.PublishedFormula
	Author string          `json:"author"`
	Votes  int64           `json:"votes"`
	Data   json.RawMessage `gorm:"-" json:"data"`
}

func publish(c *gin.Context, db *gorm.DB, owner uint) {
	var p struct {
		ID string `uri:"id" binding:"required,uuid,lowercase"`
	}
	var req struct {
		Revision string `json:"revision" binding:"required,len=16,hexadecimal"`
	}
	if !valid(c, c.ShouldBindUri(&p)) || !valid(c, c.ShouldBindJSON(&req)) {
		return
	}
	var publication model.PublishedFormula
	err := db.Transaction(func(tx *gorm.DB) error {
		var row model.PrivateFormula
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id = ? AND id = ?", owner, p.ID).Take(&row).Error; err != nil {
			return err
		}
		if req.Revision != row.Revision {
			return errConflict
		}
		// Only decode fields in the public allowlist. This deliberately drops notes.
		var public Formula
		if err := json.Unmarshal([]byte(row.Content), &public); err != nil {
			return err
		}
		raw, err := json.Marshal(public)
		if err != nil {
			return err
		}
		publication = model.PublishedFormula{ID: randomID(), AuthorID: owner, Title: public.Title, Cube: public.Cube, Content: string(raw)}
		return tx.Create(&publication).Error
	})
	respond(c, gin.H{"id": publication.ID}, err)
}

type PublicationKey struct {
	ID string `uri:"id" binding:"required,len=16,hexadecimal,lowercase"`
}

func Public(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Page   int    `form:"page,default=1" binding:"min=1,max=100000"`
			Q      string `form:"q" binding:"max=200"`
			Author uint   `form:"author"`
		}
		if !valid(c, c.ShouldBindQuery(&req)) {
			return
		}
		q := db.WithContext(c.Request.Context()).Table("published_formulas p").Where("p.removed_at IS NULL")
		if c.Param("id") != "" {
			var key PublicationKey
			if !valid(c, c.ShouldBindUri(&key)) {
				return
			}
			q = q.Where("p.id = ?", key.ID)
		}
		if req.Author != 0 {
			q = q.Where("p.author_id = ?", req.Author)
		}
		if req.Q != "" {
			q = q.Where("LOCATE(?,p.content)>0", req.Q)
		}
		var total int64
		if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
			respond(c, nil, err)
			return
		}
		items := []publicItem{}
		err := q.Select("p.*, COALESCE(a.name,'') AS author, (SELECT COUNT(*) FROM formula_votes v WHERE v.publication_id = p.id) AS votes").Joins("LEFT JOIN users a ON a.id = p.author_id").Order("votes DESC, p.created_at DESC, p.id").Limit(20).Offset(20 * (req.Page - 1)).Scan(&items).Error
		for i := range items {
			items[i].Data = json.RawMessage(items[i].Content)
		}
		if err == nil && len(items) == 0 && c.Param("id") != "" {
			err = gorm.ErrRecordNotFound
		}
		respond(c, gin.H{"items": items, "total": total}, err)
	}
}

func Remove(db *gorm.DB, admin bool) gin.HandlerFunc {
	return authenticated(db, func(c *gin.Context, tx *gorm.DB, owner uint) {
		var key PublicationKey
		if !valid(c, c.ShouldBindUri(&key)) {
			return
		}
		q := tx.Model(&model.PublishedFormula{}).Where("id = ? AND removed_at IS NULL", key.ID)
		if !admin {
			q = q.Where("author_id = ?", owner)
		}
		res := q.Update("removed_at", time.Now())
		err := res.Error
		if err == nil && res.RowsAffected == 0 {
			err = gorm.ErrRecordNotFound
		}
		respond(c, gin.H{}, err)
	})
}

func reactions(c *gin.Context, db *gorm.DB, owner uint) {
	var votes []string
	if err := db.Model(&model.FormulaVote{}).Where("user_id = ?", owner).Pluck("publication_id", &votes).Error; err != nil {
		respond(c, nil, err)
		return
	}
	var favorites []model.FormulaFavorite
	err := db.Where("user_id = ?", owner).Order("created_at DESC").Find(&favorites).Error
	items := make([]gin.H, 0, len(favorites))
	for _, s := range favorites {
		items = append(items, gin.H{"id": s.PublicationID, "data": json.RawMessage(s.Snapshot)})
	}
	respond(c, gin.H{"favorites": items, "votes": votes}, err)
}

func react(c *gin.Context, db *gorm.DB, owner uint) {
	var key struct {
		PublicationKey
		Kind string `uri:"kind" binding:"required,oneof=vote favorite"`
	}
	if !valid(c, c.ShouldBindUri(&key)) {
		return
	}
	vote := model.FormulaVote{UserID: owner, PublicationID: key.ID}
	favorite := model.FormulaFavorite{UserID: owner, PublicationID: key.ID}
	err := db.Transaction(func(tx *gorm.DB) error {
		if c.Request.Method == "DELETE" {
			if key.Kind == "vote" {
				return tx.Delete(&vote).Error
			}
			return tx.Delete(&favorite).Error
		}
		var p model.PublishedFormula
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("id = ? AND removed_at IS NULL", key.ID).Take(&p).Error; err != nil {
			return err
		}
		insert := tx.Clauses(clause.OnConflict{DoNothing: true})
		if key.Kind == "vote" {
			return insert.Create(&vote).Error
		}
		favorite.Snapshot = p.Content
		return insert.Create(&favorite).Error
	})
	respond(c, gin.H{}, err)
}
