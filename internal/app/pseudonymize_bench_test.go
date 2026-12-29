package app

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strings"
	"testing"
)

// benchmarkShopDump follows the lookup order in TestFilterMergesOnePersonAcrossTables.
// Mix registered customers with returning guests, then resolve addresses by order ID.
func benchmarkShopDump() string {
	const rows = 8192
	var sql strings.Builder
	sql.WriteString(createTable("wp_wc_orders", "id", "status", "customer_id", "billing_email", "ip_address", "user_agent", "customer_note", "transaction_id"))
	benchmarkInsert(&sql, "wp_wc_orders", rows, func(i int) string {
		email := "anna@real.test"
		if i%4 != 0 {
			email = fmt.Sprintf("guest%d@real.test", i%1024)
		}
		return fmt.Sprintf("(%d,'wc-completed',0,'%s','203.0.113.1','UA','Leave at door','tx-%d')", i, email, i)
	})
	sql.WriteString(createTable("wp_wc_order_addresses", "id", "order_id", "address_type", "first_name", "last_name", "city", "country", "email"))
	benchmarkInsert(&sql, "wp_wc_order_addresses", rows, func(i int) string {
		return fmt.Sprintf("(%d,%d,'shipping','Greta','Guest','Hamburg','DE',NULL)", i, i)
	})
	return usersDump(sql.String())
}

// Split the dump into extended inserts so several statements can run in parallel.
func benchmarkInsert(sql *strings.Builder, table string, rows int, row func(int) string) {
	const batch = 512
	for i := range rows {
		if i%batch == 0 {
			fmt.Fprintf(sql, "INSERT INTO `%s` VALUES\n", table)
		}
		sql.WriteString(row(i + 1))
		if (i+1)%batch == 0 || i+1 == rows {
			sql.WriteString(";\n")
		} else {
			sql.WriteString(",\n")
		}
	}
}

// Exercise the generic scan for plugin data without an adapter. Both the nested
// byte counts and JSON escapes need rewriting when an address changes length.
func benchmarkPluginDump(unique bool) string {
	var sql strings.Builder
	sql.WriteString(createTable("wp_custom", "id", "plain", "nested", "json"))
	benchmarkInsert(&sql, "wp_custom", 8192, func(i int) string {
		// Keep the same encoded lengths while varying every plugin field.
		if unique {
			return fmt.Sprintf(`(%d,'Contact Anna Real at guest%d@real.test','a:1:{s:1:\"x\";s:37:\"a:1:{s:1:\"e\";s:15:\"%04d@real.test.\";}\";}','{\"phone\":\"0170 7654321\",\"note\":\"mail g%04d\\u0040real.test\"}')`, i, i, i, i)
		}
		return fmt.Sprintf(`(%d,'Contact Anna Real at guest%d@real.test','a:1:{s:1:\"x\";s:37:\"a:1:{s:1:\"e\";s:15:\"anna@real.test.\";}\";}','{\"phone\":\"0170 7654321\",\"note\":\"mail guest\\u0040real.test\"}')`, i, i)
	})
	return usersDump(sql.String())
}

func BenchmarkFilter(b *testing.B) {
	for _, tc := range []struct {
		name string
		dump func() string
		gzip bool
	}{
		{"Shop", benchmarkShopDump, false},
		{"Plugin", func() string { return benchmarkPluginDump(false) }, false},
		{"PluginUnique", func() string { return benchmarkPluginDump(true) }, false},
		{"ShopGzip", benchmarkShopDump, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			spec, err := buildPseudonymizeSpec(Config{})
			if err != nil {
				b.Fatal(err)
			}
			sql := tc.dump()
			// Compare throughput in uncompressed SQL bytes for both paths.
			b.SetBytes(int64(len(sql)))
			b.ReportAllocs()
			if tc.gzip {
				var stream bytes.Buffer
				stream.WriteString(tablePrefixMarker + "wp_\n" + dumpStreamMarker + "1\n")
				writer, err := gzip.NewWriterLevel(&stream, gzip.BestSpeed)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := io.WriteString(writer, sql); err != nil {
					b.Fatal(err)
				}
				if err := writer.Close(); err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					if _, _, err := filterDumpStream(b.Context(), bytes.NewReader(stream.Bytes()), io.Discard, spec); err != nil {
						b.Fatal(err)
					}
				}
				return
			}
			for b.Loop() {
				filter, err := newPseudonymizeFilter(spec, "wp_", 1)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := filter.run(b.Context(), strings.NewReader(sql), io.Discard); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
