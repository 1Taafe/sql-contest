package sandbox

import (
	"errors"
	"reflect"
	"testing"
)

func TestValidateSelect(t *testing.T) {
	ok := map[string]string{
		"select 1":                   "select 1",
		" SELECT 1 ; ":               "SELECT 1",
		"select ';' from t; -- done": "select ';' from t",
		"/* c */ with x as (select 1) select * from x;;": "/* c */ with x as (select 1) select * from x",
		"(select 1) union (select 2)":                    "(select 1) union (select 2)",
		"select $$a;b$$":                                 "select $$a;b$$",
	}
	for in, want := range ok {
		got, err := ValidateSelect(in, true)
		if err != nil || got != want {
			t.Errorf("ValidateSelect(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]string{
		"":                        "empty_query",
		"-- nothing":              "empty_query",
		"select 1; drop table t":  "multiple_statements",
		"delete from t":           "only_select",
		"alter session set x = 1": "only_select",
		"with function f return number is begin return 1; end; select f from dual": "only_select",
	}
	for in, want := range bad {
		_, err := ValidateSelect(in, false)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Code != want {
			t.Errorf("ValidateSelect(%q) error = %v; want %s", in, err, want)
		}
	}
}

func TestSplitOracleScript(t *testing.T) {
	script := `
SET DEFINE OFF
-- tables
CREATE TABLE t (id NUMBER, name VARCHAR2(20));
INSERT INTO t VALUES (1, 'a;b');
/
CREATE OR REPLACE TRIGGER trg BEFORE INSERT ON t FOR EACH ROW
BEGIN
  :new.id := 1;
END;
/
INSERT INTO t VALUES (2, 'c')`
	want := []string{
		"CREATE TABLE t (id NUMBER, name VARCHAR2(20))",
		"INSERT INTO t VALUES (1, 'a;b')",
		"CREATE OR REPLACE TRIGGER trg BEFORE INSERT ON t FOR EACH ROW\nBEGIN\n  :new.id := 1;\nEND;",
		"INSERT INTO t VALUES (2, 'c')",
	}
	if got := SplitOracleScript(script); !reflect.DeepEqual(got, want) {
		t.Errorf("SplitOracleScript = %q", got)
	}
}

func res(kinds []string, rows ...[]string) *Result {
	r := &Result{}
	for _, k := range kinds {
		r.Columns = append(r.Columns, Column{Kind: k})
	}
	for _, row := range rows {
		cells := make([]*string, len(row))
		for i := range row {
			if row[i] != "NULL" {
				cells[i] = &row[i]
			}
		}
		r.Rows = append(r.Rows, cells)
	}
	return r
}

func TestCompare(t *testing.T) {
	nt := []string{KindNum, KindText}
	a := res(nt, []string{"1", "x"}, []string{"2.50", "NULL"})
	b := res(nt, []string{"2.5", "NULL"}, []string{"1.000000", "x  "})
	if ok, why := Compare(a, b, false); !ok {
		t.Errorf("unordered compare failed: %s", why)
	}
	if ok, why := Compare(a, b, true); ok || why != "order_mismatch" {
		t.Errorf("ordered compare = %v, %s", ok, why)
	}
	if ok, why := Compare(a, res(nt, []string{"1", "x"}), false); ok || why != "row_count_mismatch" {
		t.Errorf("row count compare = %v, %s", ok, why)
	}
	if ok, why := Compare(a, res([]string{KindNum}, []string{"1"}, []string{"2.5"}), false); ok || why != "columns_mismatch" {
		t.Errorf("columns compare = %v, %s", ok, why)
	}
	// An Oracle DATE at midnight equals a PostgreSQL date.
	d1 := res([]string{KindTime}, []string{"2024-01-01 00:00:00"})
	d2 := res([]string{KindTime}, []string{"2024-01-01"})
	if ok, _ := Compare(d1, d2, true); !ok {
		t.Error("dates differ")
	}
	for in, want := range map[string]string{".5": "0.5", "-0.0": "0", "1e3": "1000", "0.33333333333333": "0.333333", "NaN": "NaN", "007": "7"} {
		if got := canonNumber(in); got != want {
			t.Errorf("canonNumber(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitPostgres(t *testing.T) {
	script := `-- employees
CREATE TABLE t (id int, s text DEFAULT 'a;b');
CREATE FUNCTION f(x int) RETURNS int LANGUAGE plpgsql AS $fn$
BEGIN
  RETURN x + 1; -- ;
END;
$fn$;
CREATE OR REPLACE FUNCTION g() RETURNS int LANGUAGE sql
BEGIN ATOMIC
  SELECT CASE WHEN 1 = 1 THEN 1 ELSE 2 END;
  SELECT 2;
END;
/* outer /* nested ; */ still comment ; */ SELECT E'it\'s;', $$;$$;
;;
SELECT (1;2)`
	want := []string{
		"-- employees\nCREATE TABLE t (id int, s text DEFAULT 'a;b')",
		"CREATE FUNCTION f(x int) RETURNS int LANGUAGE plpgsql AS $fn$\nBEGIN\n  RETURN x + 1; -- ;\nEND;\n$fn$",
		"CREATE OR REPLACE FUNCTION g() RETURNS int LANGUAGE sql\nBEGIN ATOMIC\n  SELECT CASE WHEN 1 = 1 THEN 1 ELSE 2 END;\n  SELECT 2;\nEND",
		"/* outer /* nested ; */ still comment ; */ SELECT E'it\\'s;', $$;$$",
		"SELECT (1;2)",
	}
	if got := splitPostgres(script); !reflect.DeepEqual(got, want) {
		t.Errorf("splitPostgres =\n%q\nwant\n%q", got, want)
	}
}

func TestPgForbidden(t *testing.T) {
	for stmt, want := range map[string]string{
		"commit":                                "transaction_control",
		"  End":                                 "transaction_control",
		"/* /* */ SELECT 1 */ COMMIT AND CHAIN": "transaction_control",
		"\f\vrollback":                          "transaction_control",
		"-- x\nSAVEPOINT a":                     "transaction_control",
		"release savepoint a":                   "transaction_control",
		"prepare transaction 'x'":               "transaction_control",
		"start transaction":                     "transaction_control",
		"BEGIN":                                 "transaction_control",
		"abort":                                 "transaction_control",
		"copy t from stdin":                     "copy_not_supported",
		"prepare p as select 1":                 "",
		"select 'commit'":                       "",
		"do $$ begin commit; end $$":            "",
		"create function f() returns void as $$ begin end $$ language plpgsql": "",
		"(select 1)": "",
	} {
		if got := pgForbidden(stmt); got != want {
			t.Errorf("pgForbidden(%q) = %q, want %q", stmt, got, want)
		}
	}
}

func TestSplitOracleScriptExtras(t *testing.T) {
	script := `SET SERVEROUTPUT ON
EXEC raise_salary(10);
execute p('a;b')
WITH FUNCTION dbl(x NUMBER) RETURN NUMBER IS BEGIN RETURN x * 2; END;
SELECT dbl(2) FROM dual;
/
SELECT 1 FROM dual`
	want := []string{
		"BEGIN raise_salary(10); END;",
		"BEGIN p('a;b'); END;",
		"WITH FUNCTION dbl(x NUMBER) RETURN NUMBER IS BEGIN RETURN x * 2; END;\nSELECT dbl(2) FROM dual",
		"SELECT 1 FROM dual",
	}
	if got := SplitOracleScript(script); !reflect.DeepEqual(got, want) {
		t.Errorf("SplitOracleScript =\n%q\nwant\n%q", got, want)
	}
}

func TestOraTagAndUnits(t *testing.T) {
	for stmt, want := range map[string]string{
		"create or replace editionable function f return number is begin return 1; end;": "CREATE FUNCTION",
		"CREATE GLOBAL TEMPORARY TABLE t (x int)":                                        "CREATE TABLE",
		"create or replace package   body p as end;":                                     "CREATE PACKAGE BODY",
		"DROP MATERIALIZED VIEW mv":                                                      "DROP MATERIALIZED VIEW",
		"BEGIN NULL; END;":                                                               "PL/SQL",
		"grant select on t to x":                                                         "GRANT",
	} {
		if got := oraTag(stmt, nil); got != want {
			t.Errorf("oraTag(%q) = %q, want %q", stmt, got, want)
		}
	}
	m := oraUnitRe.FindStringSubmatch(`create or replace trigger "My Trg" before insert on t begin null; end;`)
	if m == nil || m[1] != "trigger" || m[2] != `"My Trg"` {
		t.Errorf("oraUnitRe = %q", m)
	}
	m = oraUnitRe.FindStringSubmatch("CREATE PACKAGE BODY hr.pkg AS END;")
	if m == nil || m[1] != "PACKAGE BODY" || m[2] != "pkg" {
		t.Errorf("oraUnitRe = %q", m)
	}
}

func TestCompareAll(t *testing.T) {
	a := []*Result{res([]string{KindNum}, []string{"1"}), res([]string{KindText}, []string{"x"})}
	b := []*Result{res([]string{KindNum}, []string{"1.0"}), res([]string{KindText}, []string{"x"})}
	if ok, why := CompareAll(a, b, false); !ok {
		t.Errorf("CompareAll = %v, %s", ok, why)
	}
	if ok, why := CompareAll(a, b[:1], false); ok || why != "check_count_mismatch" {
		t.Errorf("CompareAll count = %v, %s", ok, why)
	}
	c := []*Result{res([]string{KindNum}, []string{"1"}), res([]string{KindText}, []string{"y"})}
	if ok, why := CompareAll(a, c, false); ok || why != "rows_mismatch" {
		t.Errorf("CompareAll rows = %v, %s", ok, why)
	}
}
