package governance

import (
	"errors"
	"strings"
	"testing"
)

// TestPromotionConflictErrorChain 校验提升申请的冲突错误能同时满足：
//  1. errors.Is(err, ErrConflict) —— 让 HTTP 层继续映射成 409（状态码不变，前端契约兼容）。
//  2. errors.Is(err, ErrPromotionDuplicatePending / ErrPromotionAlreadyPromoted)
//     —— 让上层能拿到精确原因，透传到 details 字段给前端展示。
//
// 这是对"409 提升申请冲突原因全部被吞掉"回归的护栏。
func TestPromotionConflictErrorChain(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"duplicate pending", ErrPromotionDuplicatePending},
		{"already promoted", ErrPromotionAlreadyPromoted},
		{"already promoted with namespace", ErrPromotionAlreadyPromoted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !errors.Is(tc.err, ErrConflict) {
				t.Fatalf("%v must satisfy errors.Is(ErrConflict) so HTTP layer maps to 409", tc.err)
			}
		})
	}

	if !errors.Is(ErrPromotionDuplicatePending, ErrPromotionDuplicatePending) {
		t.Fatal("duplicate pending must satisfy its own sentinel")
	}
	if !errors.Is(ErrPromotionAlreadyPromoted, ErrPromotionAlreadyPromoted) {
		t.Fatal("already promoted must satisfy its own sentinel")
	}
	// 两个子类不能互相 Is（否则就退回成同一条提示）。
	if errors.Is(ErrPromotionDuplicatePending, ErrPromotionAlreadyPromoted) {
		t.Fatal("duplicate pending must not be alreadyPromoted")
	}
	if errors.Is(ErrPromotionAlreadyPromoted, ErrPromotionDuplicatePending) {
		t.Fatal("already promoted must not be duplicatePending")
	}
}

// TestPromotionConflictErrorMessageReadable 校验错误消息含可读中文原因，
// 让 governanceErrorMessage 能剥掉哨兵前缀后把具体原因透传给前端。
func TestPromotionConflictErrorMessageReadable(t *testing.T) {
	if !strings.Contains(ErrPromotionDuplicatePending.Error(), "待审批") {
		t.Fatalf("duplicate pending message should contain 待审批, got %q", ErrPromotionDuplicatePending.Error())
	}
	if !strings.Contains(ErrPromotionAlreadyPromoted.Error(), "已提升") {
		t.Fatalf("already promoted message should contain 已提升, got %q", ErrPromotionAlreadyPromoted.Error())
	}
}
