package data

import (
	"encoding/json"
	"log"

	"github.com/GMWalletApp/epusdt/config"
	"github.com/GMWalletApp/epusdt/model/dao"
	"github.com/GMWalletApp/epusdt/model/mdb"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// One atomic, insert-only upgrade. Keep legacy settings intact for rollback.
// Read the DB directly: a cache miss must not be mistaken for a fresh install.
func EnsureUSDTPricing() error {
	err := dao.Mdb.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		var rows []mdb.Setting
		if err := tx.Where("`key` IN ?", []string{config.VerifiedRateSettingKey, config.LegacyVerifiedRateSettingKey, mdb.SettingKeyRateForcedRateList, mdb.SettingKeyRateMode, mdb.SettingKeyEpayDefaultCurrency}).Find(&rows).Error; err != nil {
			return err
		}
		values := map[string]string{}
		for _, r := range rows {
			if r.Key == config.VerifiedRateSettingKey {
				return nil
			}
			values[r.Key] = r.Value
		}
		c, err := config.InitialUSDTPolicy(func(k string) string { return values[k] })
		if err != nil {
			// Leave the old row intact. With no new policy, GetVerifiedRateConfig
			// returns an error to checkout but the admin can still sign in and fix it.
			log.Print("[pricing] legacy USDT pricing needs review; new USDT quotes paused")
			return nil
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&mdb.Setting{Group: "rate", Key: config.VerifiedRateSettingKey, Value: string(raw), Type: "json"}).Error
	})
	if err != nil {
		return err
	}
	return ReloadSettings()
}
