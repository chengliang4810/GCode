package engine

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
const statisticsFile = "engine-statistics.json"

type persistedStatistics struct {
	Format           int                                      `json:"format"`
	Metrics          map[string]contracts.ConversationMetrics `json:"metrics"`
	ApplicationUsage *contracts.ApplicationUsage              `json:"applicationUsage,omitempty"`
}

func statisticsPath(root string) string {
	return filepath.Join(root, statisticsFile)
}

// readStatistics loads the dedicated statistics file. When it does not exist
// yet (data written before the split), the projections embedded in engine.json
// are used once and the next eligible full commit writes the dedicated file.
// The boolean reports whether the statistics came from the older layout.
func readStatistics(root string, indexData []byte) (persistedStatistics, bool, error) {
	data, err := os.ReadFile(statisticsPath(root))
	if err == nil {
		var stats persistedStatistics
		if err := json.Unmarshal(data, &stats); err != nil {
			return stats, false, fmt.Errorf("read engine statistics: %w", err)
		}
		if stats.Format != engineDiskFormat {
			return stats, false, errors.New("unsupported engine statistics format; existing data was not changed")
		}
		return stats, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return persistedStatistics{}, false, err
	}
	stats, err := legacyStatistics(indexData)
	return stats, true, err
}

func legacyStatistics(indexData []byte) (persistedStatistics, error) {
	var legacy struct {
		Snapshot struct {
			Metrics          map[string]contracts.ConversationMetrics `json:"metrics"`
			ApplicationUsage *contracts.ApplicationUsage              `json:"applicationUsage"`
		} `json:"snapshot"`
	}
	if err := json.Unmarshal(indexData, &legacy); err != nil {
		return persistedStatistics{}, fmt.Errorf("read engine statistics: %w", err)
	}
	return persistedStatistics{
		Format:           engineDiskFormat,
		Metrics:          legacy.Snapshot.Metrics,
		ApplicationUsage: legacy.Snapshot.ApplicationUsage,
	}, nil
}

// readCommittedStatistics reads the statistics belonging to the committed
// engine.json plus its bytes. Callers must pass the index bytes they read.
func readCommittedStatistics(root string, indexData []byte) (persistedStatistics, error) {
	stats, _, err := readStatistics(root, indexData)
	return stats, err
}

func writeStatistics(root string, stats persistedStatistics) error {
	stats.Format = engineDiskFormat
	data, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	return storage.WriteJSONBytes(statisticsPath(root), data)
}
