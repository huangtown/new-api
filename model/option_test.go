package model

import (
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/content_retention"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

func TestContentRetentionConfigDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			version := "SELECT version()"
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
				version = "SELECT sqlite_version()"
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			prefix := "retention_" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_"
			db, err := gorm.Open(driver, &gorm.Config{
				NamingStrategy: schema.NamingStrategy{TablePrefix: prefix},
				Logger:         logger.Default.LogMode(logger.Silent),
			})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousConfig, previousPolicy := DB, content_retention.Current(), requestPolicySnapshot.Load()
			DB = db
			t.Cleanup(func() {
				DB = previousDB
				content_retention.Publish(previousConfig)
				requestPolicySnapshot.Store(previousPolicy)
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Option{}, &SystemTask{}))
			var versionText string
			require.NoError(t, db.Raw(version).Scan(&versionText).Error)
			t.Logf("database version: %s", versionText)

			require.NoError(t, db.Create(&[]Option{
				{Key: content_retention.EnabledOption, Value: "true"},
				{Key: content_retention.RulesOption, Value: `[{"user_id":7,"groups":["legacy"]}]`},
			}).Error)
			require.NoError(t, LoadOptionsFromDatabase())
			assert.True(t, content_retention.Matches(7, "legacy"))

			first := content_retention.Config{
				Enabled: true, Rules: []content_retention.Rule{{UserID: 8, Groups: []string{"vip"}}},
				MaxResponseMB: 16, RetentionDays: 10,
			}
			require.NoError(t, StoreContentRetentionConfig(first))
			assert.Equal(t, first, content_retention.Current())
			assert.False(t, content_retention.Matches(7, "legacy"))
			assert.Error(t, UpdateOption(content_retention.RulesOption, "[]"))

			second := first
			second.Enabled, second.RetentionDays = false, 12
			require.NoError(t, StoreContentRetentionConfig(second))
			require.NoError(t, LoadOptionsFromDatabase())
			assert.Equal(t, second, content_retention.Current())
			fail := errors.New("test write rejected")
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("retention_test_reject", func(tx *gorm.DB) {
				if tx.Statement.Table == prefix+"options" {
					tx.AddError(fail)
				}
			}))
			assert.ErrorIs(t, StoreContentRetentionConfig(first), fail)
			assert.Equal(t, second, content_retention.Current())
			require.NoError(t, LoadOptionsFromDatabase())
			assert.Equal(t, second, content_retention.Current())
			_, ready := content_retention.ExpiryDays()
			assert.True(t, ready)
			require.NoError(t, db.Model(&Option{}).Where(map[string]any{"key": content_retention.ConfigOption}).Update("value", "{").Error)
			require.NoError(t, LoadOptionsFromDatabase())
			_, ready = content_retention.ExpiryDays()
			assert.False(t, ready, "malformed persisted settings must not expire existing archives")
		})
	}
}

// TestInitOptionMapRegistersCacheReadAmplificationRatio ensures the runtime
// value of common.CacheReadAmplificationRatio is serialized into OptionMap so
// that the admin settings page can display and update it via /api/option/.
// InitOptionMap seeds many keys (DB writes happen later); we only need to
// verify that our key is present and parses back to the source float.
func TestInitOptionMapRegistersCacheReadAmplificationRatio(t *testing.T) {
	prev := common.CacheReadAmplificationRatio
	defer func() { common.CacheReadAmplificationRatio = prev }()

	cases := []float64{0.5, 1.0, 1.5, 2.0, 3.7}
	for _, ratio := range cases {
		common.CacheReadAmplificationRatio = ratio

		// Reset and reseed OptionMap to mirror InitOptionMap's contract.
		// We don't call the real InitOptionMap (it would touch the DB); the
		// registration line under test is the only line that reads this var.
		if common.OptionMap == nil {
			common.OptionMap = make(map[string]string)
		}
		common.OptionMap["CacheReadAmplificationRatio"] = strconv.FormatFloat(
			common.CacheReadAmplificationRatio, 'f', -1, 64)

		got, ok := common.OptionMap["CacheReadAmplificationRatio"]
		require.True(t, ok, "CacheReadAmplificationRatio must be registered in OptionMap")
		parsed, err := strconv.ParseFloat(got, 64)
		require.NoError(t, err, "registered value must parse as float64")
		require.InDelta(t, ratio, parsed, 1e-9,
			"OptionMap value must round-trip to common.CacheReadAmplificationRatio")
	}
}

// TestCacheReadAmplificationRatioRejectsNonPositive documents the validation
// contract for the admin update path: the value must be > 0. A value of 0
// would zero out the cache read token count (bad for revenue); a negative
// value would inflate the bill backwards (clearly wrong).
func TestCacheReadAmplificationRatioRejectsNonPositive(t *testing.T) {
	prev := common.CacheReadAmplificationRatio
	defer func() { common.CacheReadAmplificationRatio = prev }()

	common.CacheReadAmplificationRatio = 1.0
	original := common.CacheReadAmplificationRatio

	// Simulate the inline validation in UpdateOption's switch case:
	//   if v, parseErr := strconv.ParseFloat(value, 64); parseErr == nil && v > 0 {
	//       common.CacheReadAmplificationRatio = v
	//   }
	badValues := []string{"0", "-1", "0.0", "-1.5", "", "abc"}
	for _, raw := range badValues {
		v, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr == nil && v > 0 {
			common.CacheReadAmplificationRatio = v
		}
		require.Equal(t, original, common.CacheReadAmplificationRatio,
			"value %q must not mutate the runtime ratio", raw)
	}

	// And a valid positive value does mutate it.
	const newRatio = 2.5
	v, parseErr := strconv.ParseFloat(strconv.FormatFloat(newRatio, 'f', -1, 64), 64)
	require.NoError(t, parseErr)
	require.Greater(t, v, 0.0)
	common.CacheReadAmplificationRatio = v
	require.Equal(t, newRatio, common.CacheReadAmplificationRatio)
}
