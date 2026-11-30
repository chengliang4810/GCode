package workflow

// 边檐：时间线横向滚动时，滚到视口外的站折叠到那一侧，用同一枚小灯表示，
// 点一下把那一站带回来。这里只算几何，不画东西。

const (
	// LedgeLamp 是边檐上一枚灯的直径。
	LedgeLamp float32 = 10
	// LedgePitch 是相邻两枚灯的间距。
	LedgePitch float32 = 16
	// LedgeFade 是轨道在檐旁淡出的宽度：檐要落在干净的底上。
	LedgeFade float32 = 40
	// LedgeMaxLamps 是边檐上最多露几枚灯。
	LedgeMaxLamps = 3
)

// 边檐在哪一侧。
const (
	LedgeLeft  = "left"
	LedgeRight = "right"
)

// TimelineFold 是滚到视口外的站，按站的下标升序分到两侧。
type TimelineFold struct {
	Left  []int
	Right []int
}

// Folded reports whether any station is folded away.
func (f TimelineFold) Folded() bool { return len(f.Left)+len(f.Right) > 0 }

// LedgeLamps 是边檐上真正露出的灯（最多 LedgeMaxLamps 枚，靠内容的一端优先）
// 与没露出的数量。
func LedgeLamps(indexes []int, side string) (shown []int, more int) {
	if len(indexes) <= LedgeMaxLamps {
		return append([]int(nil), indexes...), 0
	}
	more = len(indexes) - LedgeMaxLamps
	if side == LedgeLeft {
		return append([]int(nil), indexes[more:]...), more
	}
	return append([]int(nil), indexes[:LedgeMaxLamps]...), more
}
