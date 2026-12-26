package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// jsonValue is a table cell that holds one JSON value in backticks, such as `5` or `"system"`.
var jsonValue = regexp.MustCompile("^`([^`]+)`$")

// TestDocTable checks the field table of docs/config.md against [Default]: one row for each field of the file,
// and each default in JSON form is the default of the code. A field outside views must give its default that way.
func TestDocTable(t *testing.T) {
	rows := docRows(t)
	want := codeDefaults()
	for name := range rows {
		if _, known := want[name]; !known {
			t.Errorf("docs/config.md has a row for %q, which is not a field", name)
		}
	}
	for name, v := range want {
		cell, found := rows[name]
		if !found {
			t.Errorf("docs/config.md has no row for %q", name)
			continue
		}
		m := jsonValue.FindStringSubmatch(cell)
		if m == nil {
			if !strings.HasPrefix(name, "views") {
				t.Errorf("%q: the default %q is not one JSON value in backticks", name, cell)
			}
			continue
		}
		got := reflect.New(v.Type())
		if err := json.Unmarshal([]byte(m[1]), got.Interface()); err != nil {
			t.Errorf("%q: the default %s does not parse as %s: %v", name, m[1], v.Type(), err)
			continue
		}
		if !reflect.DeepEqual(got.Elem().Interface(), v.Interface()) {
			t.Errorf("%q: docs/config.md says %s, the code default is %#v", name, m[1], v.Interface())
		}
	}
}

// docRows reads the field table of docs/config.md: the field name of each row and its default cell.
func docRows(t *testing.T) map[string]string {
	b, err := os.ReadFile(filepath.Join("..", "docs", "config.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for line := range strings.Lines(string(b)) {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) < 6 || !jsonValue.MatchString(strings.TrimSpace(cells[1])) {
			continue // not a row of the field table: its first cell is a field name in backticks
		}
		name := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if _, twice := rows[name]; twice {
			t.Errorf("docs/config.md has two rows for %q", name)
		}
		rows[name] = strings.TrimSpace(cells[2])
	}
	return rows
}

// codeDefaults gives each field of the file, by its name in docs/config.md, with its value in [Default].
// A field of a view takes the value of the first default view that sets it, else its zero value.
func codeDefaults() map[string]reflect.Value {
	d := reflect.ValueOf(Default())
	want := map[string]reflect.Value{}
	for i := range d.NumField() {
		name, v := jsonName(d.Type().Field(i)), d.Field(i)
		switch v.Kind() {
		case reflect.Struct:
			for j := range v.NumField() {
				want[name+"."+jsonName(v.Type().Field(j))] = v.Field(j)
			}
		case reflect.Slice:
			want[name] = v
			view := v.Type().Elem()
			for j := range view.NumField() {
				key := name + "[]." + jsonName(view.Field(j))
				want[key] = reflect.Zero(view.Field(j).Type)
				for k := range v.Len() {
					if f := v.Index(k).Field(j); !f.IsZero() {
						want[key] = f
						break
					}
				}
			}
		default:
			want[name] = v
		}
	}
	return want
}

// jsonName is the name of f in the JSON file.
func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}
