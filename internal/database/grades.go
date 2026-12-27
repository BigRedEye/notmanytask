package database

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bigredeye/notmanytask/internal/models"
)

func (db *DataBase) InTransaction(ctx context.Context, f func(*DataBase) error) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return f(&DataBase{tx})
	})
}

// LockGradeRecords must run in a transaction. Lock the students in a stable
// order so overlapping imports and group changes cannot race the membership
// check, even for students without any grades yet.
func (db *DataBase) LockGradeRecords(group string, logins []string) (map[string]map[string]models.OverriddenScore, error) {
	var members []string
	err := db.Model(&models.User{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("group_name = ? AND gitlab_login IN ?", group, logins).
		Order("id").Pluck("gitlab_login", &members).Error
	if err != nil {
		return nil, err
	}

	var records []models.OverriddenScore
	if err := db.Find(&records, "gitlab_login IN ?", members).Error; err != nil {
		return nil, err
	}
	byLogin := make(map[string]map[string]models.OverriddenScore, len(members))
	for _, login := range members {
		byLogin[login] = make(map[string]models.OverriddenScore)
	}
	for _, record := range records {
		byLogin[record.GitlabLogin][record.Task] = record
	}
	return byLogin, nil
}
