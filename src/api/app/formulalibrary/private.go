package formulalibrary

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/guojia99/cubing-pro/src/api/exception"
	"github.com/guojia99/cubing-pro/src/api/middleware"
	model "github.com/guojia99/cubing-pro/src/internel/database/model/formulalibrary"
	"github.com/guojia99/cubing-pro/src/internel/database/model/user"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"strings"
)

// An absent setup in old backups is different from an explicitly solved puzzle ("").
type Formula struct {
	Title     string   `json:"title" binding:"required,max=200"`
	Cube      string   `json:"cube" binding:"required,max=64"`
	Setup     *string  `json:"setup" binding:"omitempty,max=16384"`
	Tags      []string `json:"tags" binding:"max=64,dive,required,max=80"`
	Solutions []string `json:"solutions" binding:"required,min=1,max=100,dive,required,max=16384"`
}

type document struct {
	Formula
	Notes string `json:"notes"`
}

type entry struct {
	model.PrivateFormula
	Data json.RawMessage `json:"data"`
}

type usage struct {
	Used      int64 `json:"used"`
	Total     int64 `json:"total"`
	Remaining int64 `json:"remaining"`
}

var (
	errConflict = errors.New("revision_conflict")
	errQuota    = errors.New("quota_exceeded")
	errInvalid  = errors.New("invalid_formula")
)

func randomID() string {
	var v [8]byte
	rand.Read(v[:])
	return hex.EncodeToString(v[:])
}

func respond(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		exception.ResponseOK(c, data)
	case errors.Is(err, gorm.ErrRecordNotFound):
		exception.ErrResourceNotFound.ResponseWithError(c, nil)
	case errors.Is(err, errConflict), errors.Is(err, errQuota):
		c.JSON(http.StatusConflict, gin.H{"code": "409", "msg": err.Error()})
	case errors.Is(err, errInvalid):
		exception.ErrRequestBinding.ResponseWithError(c, err)
	default:
		exception.ErrDatabase.ResponseWithError(c, err)
	}
}

func valid(c *gin.Context, err error) bool {
	if err != nil {
		exception.ErrRequestBinding.ResponseWithError(c, err)
		return false
	}
	return true
}

func authenticated(db *gorm.DB, action func(*gin.Context, *gorm.DB, uint)) gin.HandlerFunc {
	return func(c *gin.Context) {
		u, err := middleware.GetAuthUser(c)
		if !valid(c, err) {
			return
		}
		c.Header("Cache-Control", "private, no-store")
		action(c, db.WithContext(c.Request.Context()), u.ID)
	}
}

// All writers lock the same existing row before reading usage, including the
// first write and admin overrides. SUM uses server-computed UTF-8 byte lengths.
func lockOwner(tx *gorm.DB, id uint) error {
	return tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&user.User{}, id).Error
}
func measure(tx *gorm.DB, id uint) (usage, error) {
	var u usage
	var override model.FormulaQuota
	q := tx.Where("user_id = ?", id).Limit(1).Find(&override)
	if q.Error != nil {
		return u, q.Error
	}
	u.Total = model.DefaultLimit
	if q.RowsAffected > 0 {
		u.Total = override.LimitBytes
	}
	err := tx.Model(&model.PrivateFormula{}).Where("owner_id = ?", id).Select("COALESCE(SUM(bytes),0)").Scan(&u.Used).Error
	u.Remaining = max(0, u.Total-u.Used)
	return u, err
}

func AdminQuota(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var p struct {
			ID uint `uri:"id" binding:"required"`
		}
		var input struct {
			Total *int64 `json:"total" binding:"required,min=0,max=1073741824"`
		}
		if !valid(c, c.ShouldBindUri(&p)) || (c.Request.Method == http.MethodPut && !valid(c, c.ShouldBindJSON(&input))) {
			return
		}
		var u usage
		err := db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
			if err := lockOwner(tx, p.ID); err != nil {
				return err
			}
			if input.Total != nil {
				if err := tx.Save(&model.FormulaQuota{UserID: p.ID, LimitBytes: *input.Total}).Error; err != nil {
					return err
				}
			}
			var err error
			u, err = measure(tx, p.ID)
			return err
		})
		respond(c, u, err)
	}
}

func list(c *gin.Context, db *gorm.DB, id uint) {
	var u usage
	var rows []model.PrivateFormula
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		u, err = measure(tx, id)
		if err != nil {
			return err
		}
		return tx.Where("owner_id = ?", id).Order("updated_at DESC, id").Find(&rows).Error
	})
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		items = append(items, entry{row, json.RawMessage(row.Content)})
	}
	respond(c, gin.H{"items": items, "usage": u}, err)
}

type mutation struct {
	Revision string   `json:"revision" binding:"omitempty,len=16,hexadecimal"`
	Data     document `json:"data" binding:"required"`
}

func change(tx *gorm.DB, owner uint, id, revision string, data *document) (entry, error) {
	if err := lockOwner(tx, owner); err != nil {
		return entry{}, err
	}
	var row model.PrivateFormula
	result := tx.Where("owner_id = ? AND id = ?", owner, id).Limit(1).Find(&row)
	if result.Error != nil {
		return entry{}, result.Error
	}
	if data == nil {
		if result.RowsAffected == 0 {
			return entry{}, gorm.ErrRecordNotFound
		}
		if revision != row.Revision {
			return entry{}, errConflict
		}
		return entry{}, tx.Delete(&row).Error
	}
	if strings.TrimSpace(data.Title) == "" || strings.TrimSpace(data.Cube) == "" {
		return entry{}, errInvalid
	}
	for _, s := range data.Solutions {
		if strings.TrimSpace(s) == "" {
			return entry{}, errInvalid
		}
	}
	if data.Tags == nil {
		data.Tags = []string{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return entry{}, err
	}
	if row.Content == string(raw) {
		return entry{row, raw}, nil
	}
	if revision != row.Revision {
		return entry{}, errConflict
	}
	size := int64(len(raw))
	if size > row.Bytes {
		u, err := measure(tx, owner)
		if err != nil {
			return entry{}, err
		}
		if size-row.Bytes > u.Remaining {
			return entry{}, errQuota
		}
	}
	row = model.PrivateFormula{OwnerID: owner, ID: id, Revision: randomID(), Content: string(raw), Bytes: size}
	if err := tx.Save(&row).Error; err != nil {
		return entry{}, err
	}
	return entry{row, raw}, nil
}

func mutate(c *gin.Context, db *gorm.DB, owner uint) {
	var p struct {
		ID string `uri:"id" binding:"required,uuid,lowercase"`
	}
	if !valid(c, c.ShouldBindUri(&p)) {
		return
	}
	var req mutation
	var data *document
	if c.Request.Method == http.MethodPut {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<20)
		if !valid(c, c.ShouldBindJSON(&req)) {
			return
		}
		data = &req.Data
	} else {
		req.Revision = c.Query("revision")
	}
	var item entry
	var u usage
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		item, err = change(tx, owner, p.ID, req.Revision, data)
		if err != nil {
			return err
		}
		u, err = measure(tx, owner)
		return err
	})
	respond(c, gin.H{"item": item, "usage": u}, err)
}

func RegisterUser(group *gin.RouterGroup, db *gorm.DB) {
	g := group.Group("/formula-library")
	g.GET("", authenticated(db, list))
	g.POST("/:id/publish", authenticated(db, publish))
	group.GET("/shared-formulas/reactions", authenticated(db, reactions))
	group.DELETE("/shared-formulas/:id", Remove(db, false))
	group.PUT("/shared-formulas/:id/:kind", authenticated(db, react))
	group.DELETE("/shared-formulas/:id/:kind", authenticated(db, react))
	g.PUT("/:id", authenticated(db, mutate))
	g.DELETE("/:id", authenticated(db, mutate))
}
