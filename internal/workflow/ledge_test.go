package workflow

import "testing"

func TestLedgeLampsKeepsTheContentSide(t *testing.T) {
	shown, more := LedgeLamps([]int{0, 1}, LedgeLeft)
	if len(shown) != 2 || more != 0 || shown[0] != 0 || shown[1] != 1 {
		t.Fatalf("a short ledge shows every lamp: %+v %d", shown, more)
	}
	// 左檐靠内容的一端是最后一个，所以要露末三枚。
	shown, more = LedgeLamps([]int{0, 1, 2, 3, 4}, LedgeLeft)
	if more != 2 || len(shown) != 3 || shown[0] != 2 || shown[2] != 4 {
		t.Fatalf("the left ledge keeps the content-side lamps: %+v %d", shown, more)
	}
	shown, more = LedgeLamps([]int{0, 1, 2, 3, 4}, LedgeRight)
	if more != 2 || len(shown) != 3 || shown[0] != 0 || shown[2] != 2 {
		t.Fatalf("the right ledge keeps the content-side lamps: %+v %d", shown, more)
	}
}
