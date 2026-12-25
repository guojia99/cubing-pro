package wca

import (
	"slices"

	"github.com/guojia99/cubing-pro/src/robot/qq_bot/Better-Bot-Go/log"
)

type staticSyncDone struct {
	Key string `gorm:"primary_key"`
}

func (s *syncer) syncStatics() error {

	if err := s.db.AutoMigrate(&staticSyncDone{}); err != nil {
		return err
	}

	var syncFns = map[string]func() error{
		"setStaticPersonRankWithTimer":         s.setStaticPersonRankWithTimers,        // 历史成绩排名
		"setStaticSuccessRateResult":           s.setStaticSuccessRateResult,           // 达成比例
		"setStaticAllEventAvg":                 s.setStaticAllEventAvg,                 // 达成大满贯统计
		"setStaticAllEventChampionshipsPodium": s.setStaticAllEventChampionshipsPodium, // 达成某个项目大满贯

		//"setStaticDiyEventRanks": s.setStaticDiyEventRanks, // 各种组合的 event world 排名前 500
		"setStaticRankWithPersonStartYear": s.setStaticRankWithPersonStartYear, // 依据参与年份排名
		"setStaticPersonPodium":            s.setStaticPersonPodium,            // 选手领奖台数
		ratingSyncKey:                      s.setStaticRatingRankings,          // 个人评分及三类排行榜
	}

	var sds []staticSyncDone
	if err := s.db.Find(&sds).Error; err != nil {
		return err
	}

	var syncDoneKey []string
	for _, sd := range sds {
		syncDoneKey = append(syncDoneKey, sd.Key)
	}

	for key, syncFn := range syncFns {
		if slices.Contains(syncDoneKey, key) && (key != ratingSyncKey || s.ratingSyncComplete()) {
			log.Infof("sync finished for key: %s", key)
			continue
		}
		log.Infof("start sync for key: %s", key)
		if err := syncFn(); err != nil {
			log.Errorf("sync static failed, key: %s, err: %v", key, err)
			continue
		}
		if err := s.db.Save(&staticSyncDone{Key: key}).Error; err != nil {
			log.Errorf("save static sync key %s failed: %v", key, err)
			continue
		}
		log.Infof("sync finished for key: %s", key)
	}
	return ensureDiyRankingMonthlyIndex(s.db)
}
