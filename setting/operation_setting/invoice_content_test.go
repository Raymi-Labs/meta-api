package operation_setting

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func preserveInvoiceContentOptions(t *testing.T) {
	t.Helper()
	previous := GetInvoiceContentOptionsText()
	t.Cleanup(func() { LoadInvoiceContentOptionsFromDB(previous) })
}

func TestInvoiceContentOptionsDefaultsAndCopies(t *testing.T) {
	preserveInvoiceContentOptions(t)
	want := []string{"*生产生活服务*技术服务费", "*生产生活服务*信息技术服务费", "*生产生活服务*软件服务费"}
	defaults := DefaultInvoiceContentOptions()
	require.Equal(t, want, defaults)
	defaults[0] = "modified"
	require.Equal(t, want, DefaultInvoiceContentOptions())
	require.Equal(t, strings.Join(want, "\n"), DefaultInvoiceContentOptionsText())

	_, err := UpdateInvoiceContentOptions("自定义类目")
	require.NoError(t, err)
	require.Equal(t, DefaultInvoiceContentOptionsText(), LoadInvoiceContentOptionsFromDB(" \t\r\n"))
	got := GetInvoiceContentOptions()
	require.Equal(t, want, got)
	got[0] = "modified"
	require.Equal(t, want, GetInvoiceContentOptions())
	require.Equal(t, strings.Join(want, "\n"), GetInvoiceContentOptionsText())
}

func TestInvoiceContentOptionsCanonicalFormAndMembership(t *testing.T) {
	preserveInvoiceContentOptions(t)
	raw := " 乙 \r\n\r甲\r\n乙\n\tA\u3000\n a \r甲"
	items, canonical, err := ParseAndValidateInvoiceContentOptions(raw)
	require.NoError(t, err)
	require.Equal(t, []string{"乙", "甲", "A", "a"}, items)
	require.Equal(t, "乙\n甲\nA\na", canonical)
	require.Equal(t, canonical, LoadInvoiceContentOptionsFromDB(raw))
	require.Equal(t, items, GetInvoiceContentOptions())
	require.Equal(t, canonical, GetInvoiceContentOptionsText())
	require.True(t, IsAllowedInvoiceContent("A"))
	require.False(t, IsAllowedInvoiceContent(" A "))
	require.False(t, IsAllowedInvoiceContent("丙"))
	_, err = UpdateInvoiceContentOptions("A")
	require.NoError(t, err)
	require.False(t, IsAllowedInvoiceContent("a"))
}

func TestInvoiceContentOptionsValidationAndFailedReload(t *testing.T) {
	preserveInvoiceContentOptions(t)
	items := make([]string, MaxInvoiceContentOptionsCount)
	items[0] = strings.Repeat("𠮷", MaxInvoiceContentRuneLen)
	for i := 1; i < len(items); i++ {
		items[i] = fmt.Sprintf("类目%d", i)
	}
	want := strings.Join(items, "\n")
	canonical, err := UpdateInvoiceContentOptions(want + "\n" + items[0])
	require.NoError(t, err)
	require.Equal(t, want, canonical)
	for _, tc := range []struct{ raw, message string }{
		{"  \r\n\t", "开票类目至少需要保留 1 项"},
		{items[0] + "字", "单个开票类目不能超过 128 个字符"},
		{"中\t间", "开票类目不能包含控制字符"},
		{"中\u007f间", "开票类目不能包含控制字符"},
		{want + "\n多一项", "开票类目最多配置 50 项"},
	} {
		_, err := UpdateInvoiceContentOptions(tc.raw)
		require.EqualError(t, err, tc.message)
		require.Equal(t, items, GetInvoiceContentOptions())
	}
	require.Equal(t, want, LoadInvoiceContentOptionsFromDB("中\x00间"))
	require.Equal(t, items, GetInvoiceContentOptions())
}

func TestInvoiceContentOptionsConcurrentSnapshots(t *testing.T) {
	preserveInvoiceContentOptions(t)
	first := []string{"甲", "共有"}
	second := []string{"乙", "共有", "丙"}
	firstText, secondText := strings.Join(first, "\n"), strings.Join(second, "\n")
	_, err := UpdateInvoiceContentOptions(firstText)
	require.NoError(t, err)

	var workers sync.WaitGroup
	workers.Go(func() {
		for range 200 {
			if _, err := UpdateInvoiceContentOptions(firstText); err != nil {
				t.Error(err)
			}
		}
	})
	workers.Go(func() {
		for range 200 {
			if got := LoadInvoiceContentOptionsFromDB(secondText); got != secondText {
				t.Errorf("load returned %q", got)
			}
		}
	})
	for range 4 {
		workers.Go(func() {
			for range 200 {
				got := GetInvoiceContentOptions()
				if !slices.Equal(got, first) && !slices.Equal(got, second) {
					t.Errorf("partial snapshot: %q", got)
					return
				}
				got[0] = "私有副本"
				if s := GetInvoiceContentOptionsText(); s != firstText && s != secondText {
					t.Errorf("partial text: %q", s)
				}
				if !IsAllowedInvoiceContent("共有") {
					t.Error("shared entry missing")
				}
			}
		})
	}
	workers.Wait()
}
