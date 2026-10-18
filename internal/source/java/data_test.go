//go:build cgo

package java

import (
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestData(t *testing.T) {
	t.Run("unique_constraint_table_source_evidence", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Order.java": []byte(`package com.example;

import jakarta.persistence.Entity;
import jakarta.persistence.Table;
import jakarta.persistence.UniqueConstraint;

@Entity
@Table(name = "orders", uniqueConstraints = @UniqueConstraint(columnNames = {"tenant_id", "merchant_ref"}))
public class Order {
    private Long id;
}
`),
		})
		batch := DetectData(cat, source.DependencyIndex{Snapshot: cat.Snapshot}, nil)
		f := findDataFact(batch, "constraint", "unique", "com.example.Order")
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Value.Text != "tenant_id,merchant_ref" {
			t.Fatalf("constraint text = %q", f.Value.Text)
		}
		if len(f.SourceRefs) == 0 || f.SourceRefs[0].SymbolID == "" {
			t.Fatalf("missing source evidence: %#v", f.SourceRefs)
		}
	})

	t.Run("unique_constraint_column_source_evidence", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Code.java": []byte(`package com.example;

import jakarta.persistence.Entity;
import jakarta.persistence.Column;

@Entity
public class Code {
    @Column(unique = true)
    private String value;
}
`),
		})
		batch := DetectData(cat, source.DependencyIndex{Snapshot: cat.Snapshot}, nil)
		f := findDataFact(batch, "constraint", "unique", "com.example.Code")
		if f == nil || f.Value.Text != "value" {
			t.Fatalf("constraint fact = %#v", f)
		}
		if len(f.SourceRefs) == 0 {
			t.Fatalf("missing source refs")
		}
	})

	t.Run("destructive_migration_compatibility_topic", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{"src/Stub.java": []byte("package com.example; class Stub {}")})
		mig := source.MigrationSource{
			Path:        "db/V2__drop_legacy.sql",
			Side:        review.SideHead,
			ContentHash: contentHash([]byte("alter")),
			Bytes:       []byte("ALTER TABLE payments DROP COLUMN legacy_ref;"),
		}
		batch := DetectData(cat, source.DependencyIndex{Snapshot: cat.Snapshot}, []source.MigrationSource{mig})
		f := findDataFact(batch, "migration", "compatibility", mig.Path)
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Value.Text != "topic=schema.payments.compatibility" {
			t.Fatalf("topic = %q", f.Value.Text)
		}
	})

	t.Run("rollback_unknown_question", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{"src/Stub.java": []byte("package com.example; class Stub {}")})
		mig := source.MigrationSource{
			Path:        "db/V3__rollback.sql",
			Side:        review.SideHead,
			ContentHash: contentHash([]byte("rollback")),
			Bytes:       []byte("-- ROLLBACK ALTER TABLE payments ADD COLUMN legacy_ref VARCHAR(32);"),
		}
		batch := DetectData(cat, source.DependencyIndex{Snapshot: cat.Snapshot}, []source.MigrationSource{mig})
		f := findDataFact(batch, "migration", "rollback", mig.Path)
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Certainty != source.CertaintyUnknown || f.Value.Text != "unknown" {
			t.Fatalf("rollback fact = %#v", f)
		}
	})

	t.Run("unsupported_sql_dialect_diagnostic", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{"src/Stub.java": []byte("package com.example; class Stub {}")})
		mig := source.MigrationSource{
			Path:        "db/V4__tsql.sql",
			Side:        review.SideHead,
			ContentHash: contentHash([]byte("exec")),
			Bytes:       []byte("EXEC sp_rename 'payments', 'payments_v2';"),
		}
		batch := DetectData(cat, source.DependencyIndex{Snapshot: cat.Snapshot}, []source.MigrationSource{mig})
		if len(batch.Diagnostics) == 0 {
			t.Fatalf("expected diagnostic, got %#v", batch.Diagnostics)
		}
		if batch.Diagnostics[0].Code != "sql.dialect.unsupported" {
			t.Fatalf("diagnostic = %#v", batch.Diagnostics[0])
		}
	})
}

func findDataFact(batch source.FactBatch, kind, valueType, subject string) *source.Fact {
	for i := range batch.Facts {
		f := &batch.Facts[i]
		if f.Type != "java.data" || f.Kind != kind || f.Value.Type != valueType || f.Subject != subject {
			continue
		}
		return f
	}
	return nil
}
