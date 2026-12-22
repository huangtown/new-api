package model

import (
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/content_retention"
	"gorm.io/gorm/clause"
)

var contentRetentionConfigMutex sync.Mutex

// StoreContentRetentionConfig persists the complete policy in one option.
// Reloads share this lock so an older DB read cannot overwrite the local policy.
func StoreContentRetentionConfig(config content_retention.Config) error {
	config, err := content_retention.ValidateConfig(config)
	if err != nil {
		return err
	}
	encoded, err := common.Marshal(config)
	if err != nil {
		return err
	}
	contentRetentionConfigMutex.Lock()
	defer contentRetentionConfigMutex.Unlock()
	option := Option{Key: content_retention.ConfigOption, Value: string(encoded)}
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&option).Error; err != nil {
		return err
	}
	content_retention.Publish(config)
	BumpSyncTopic(SyncTopicOptions)
	return nil
}
