package overlay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const smallDiagram = `<mxfile><diagram id="d" name="d"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
	`<object bausteinsicht_id="a" id="v--a"><mxCell style="fillColor=#ffffff;" vertex="1" parent="1"/></object>` +
	`</root></mxGraphModel></diagram></mxfile>`

func TestApplyAndRemoveErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.drawio")
	mf := &MetricsFile{Metrics: []ElementMetric{{ElementID: "a", Values: map[string]float64{"x": 1}}}}
	if err := Apply(missing, mf, "x", DefaultColorScheme); err == nil || !strings.Contains(err.Error(), "reading draw.io file") {
		t.Errorf("Apply of a missing diagram: %v", err)
	}
	if err := Remove(missing); err == nil || !strings.Contains(err.Error(), "reading draw.io file") {
		t.Errorf("Remove of a missing diagram: %v", err)
	}
	path := filepath.Join(dir, "d.drawio")
	if err := os.WriteFile(path, []byte(smallDiagram), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(path, mf, "no-such-metric", DefaultColorScheme); err == nil || !strings.Contains(err.Error(), "no elements found for metric") {
		t.Errorf("a metric that nothing has: %v", err)
	}
	if _, err := LoadMetricsFile(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "reading metrics file") {
		t.Errorf("a missing metrics file: %v", err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		ro := filepath.Join(dir, "ro.drawio")
		if err := os.WriteFile(ro, []byte(smallDiagram), 0o444); err != nil {
			t.Fatal(err)
		}
		if err := Apply(ro, mf, "x", DefaultColorScheme); err == nil || !strings.Contains(err.Error(), "writing draw.io file") {
			t.Errorf("Apply to a read-only diagram: %v", err)
		}
		// A diagram with a saved fill that cannot be written back.
		marked := strings.Replace(smallDiagram, `style="fillColor=#ffffff;"`, `style="fillColor=#ff0000;" data-original-fill="#ffffff"`, 1)
		roMarked := filepath.Join(dir, "ro-marked.drawio")
		if err := os.WriteFile(roMarked, []byte(marked), 0o444); err != nil {
			t.Fatal(err)
		}
		if err := Remove(roMarked); err == nil || !strings.Contains(err.Error(), "writing draw.io file") {
			t.Errorf("Remove from a read-only diagram: %v", err)
		}
	}
}

func TestElementMetricJSON(t *testing.T) {
	var em ElementMetric
	if err := json.Unmarshal([]byte(`{"elementId": "a", "coverage": 80.5, "owner": "team", "count": 3}`), &em); err != nil {
		t.Fatal(err)
	}
	if em.ElementID != "a" || em.Values["coverage"] != 80.5 || em.Values["count"] != 3 || len(em.Values) != 2 {
		t.Errorf("only the numbers are values: %+v", em)
	}
	var odd ElementMetric
	if err := odd.UnmarshalJSON([]byte(`{"elementId": 5}`)); err != nil || odd.ElementID != "" {
		t.Errorf("an element ID that is not a string is ignored: %+v %v", odd, err)
	}
	if err := odd.UnmarshalJSON([]byte(`[1]`)); err == nil {
		t.Error("an array is not a metric")
	}
	if got := Normalize(nil, true); got == nil || len(got) != 0 {
		t.Errorf("no metrics, an empty map: %v", got)
	}
}

func TestLoadMetricsFileOfAGoodFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.json")
	if err := os.WriteFile(path, []byte(`{"metrics": [{"elementId": "a", "x": 1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := LoadMetricsFile(path)
	if err != nil || len(mf.Metrics) != 1 || mf.Metrics[0].Values["x"] != 1 {
		t.Errorf("%+v %v", mf, err)
	}
}
