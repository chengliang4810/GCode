package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// statisticsFile holds the large usage projections split out of engine.json.
// Progress saves and commits made while a turn is still running do not rewrite
// it, so a 20 MiB statistics block is not serialized every couple of seconds.
const StatisticsFile = "engine-statistics.json"

type Statistics struct {
	Format           int                                      `json:"format"`
	Metrics          map[string]contracts.ConversationMetrics `json:"metrics"`
	ApplicationUsage *contracts.ApplicationUsage              `json:"applicationUsage,omitempty"`
}

func statisticsPath(root string) string {
	return filepath.Join(root, StatisticsFile)
}

func readStatistics(root string) (Statistics, error) {
	data, err := os.ReadFile(statisticsPath(root))
	if err != nil {
		return Statistics{}, err
	}
	var stats Statistics
	if err := json.Unmarshal(data, &stats); err != nil {
		return Statistics{}, fmt.Errorf("read engine statistics: %w", err)
	}
	if stats.Format != engineDiskFormat {
		return Statistics{}, errors.New("unsupported engine statistics format")
	}
	return stats, nil
}

func writeStatistics(root string, stats Statistics) error {
	stats.Format = engineDiskFormat
	data, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	return storage.WriteJSONBytes(statisticsPath(root), data)
}
