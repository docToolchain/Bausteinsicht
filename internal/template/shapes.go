package template

const (
	shapeRounded      = "rounded=1"
	strokeGreen       = "#82b366"
	fillGreen         = "#d5e8d4"
	strokeYellow      = "#d6b656"
	fillYellow        = "#fff2cc"
	strokePurple      = "#9673a6"
	fillPurple        = "#e1d5e7"
	strokeGrey        = "#999999"
	c4DarkBlue        = "#08427b"
	c4StrokeBlue      = "#0b4884"
	c4Blue            = "#1168bd"
	c4StrokeLightBlue = "#3c7fc0"
	c4LightBlue       = "#438dd5"
	colorWhite        = "#ffffff"
	strokeCyan        = "#00acc1"
	fillCyan          = "#4dd0e1"
	strokeLightGreen  = "#66bb6a"
	fillLightGreen    = "#81c784"
	strokeViolet      = "#ab47bc"
	fillViolet        = "#ba68c8"
)

// ShapeConfig defines the draw.io shape and dimensions for a kind.
type ShapeConfig struct {
	Shape  string
	Width  int
	Height int
}

// KindShapes maps element kinds to their shape configurations.
var KindShapes = map[string]ShapeConfig{
	"person":          {Shape: "mxgraph.archimate3.actor", Width: 60, Height: 80},
	"actor":           {Shape: "mxgraph.archimate3.actor", Width: 60, Height: 80},
	"system":          {Shape: shapeRounded, Width: 160, Height: 60},
	"service":         {Shape: shapeRounded, Width: 120, Height: 60},
	"container":       {Shape: "rounded=1;container=1", Width: 200, Height: 120},
	"database":        {Shape: "mxgraph.flowchart.database", Width: 60, Height: 80},
	"datastore":       {Shape: "mxgraph.flowchart.database", Width: 60, Height: 80},
	"cache":           {Shape: "mxgraph.flowchart.stored_data", Width: 80, Height: 60},
	"queue":           {Shape: "mxgraph.flowchart.process", Width: 120, Height: 60},
	"filestore":       {Shape: "mxgraph.flowchart.stored_data", Width: 80, Height: 60},
	"component":       {Shape: shapeRounded, Width: 120, Height: 60},
	"frontend":        {Shape: shapeRounded, Width: 120, Height: 60},
	"mobile":          {Shape: "mxgraph.iphone.phone3", Width: 60, Height: 100},
	"ui":              {Shape: shapeRounded, Width: 120, Height: 60},
	"external_system": {Shape: "dashed=1;dashPattern=5 5;rounded=1", Width: 160, Height: 60},
}

// ColorStyle defines fill and stroke colors for a style preset.
type ColorStyle struct {
	Fill   string
	Stroke string
}

// StylePresets defines the visual presets for different kinds.
var StylePresets = map[string]map[string]ColorStyle{
	"default": {
		"person":          {Fill: "#dae8fc", Stroke: "#6c8ebf"},
		"actor":           {Fill: "#dae8fc", Stroke: "#6c8ebf"},
		"system":          {Fill: fillGreen, Stroke: strokeGreen},
		"service":         {Fill: fillGreen, Stroke: strokeGreen},
		"container":       {Fill: fillGreen, Stroke: strokeGreen},
		"database":        {Fill: fillYellow, Stroke: strokeYellow},
		"datastore":       {Fill: fillYellow, Stroke: strokeYellow},
		"cache":           {Fill: fillYellow, Stroke: strokeYellow},
		"queue":           {Fill: "#f8cecc", Stroke: "#b85450"},
		"filestore":       {Fill: fillYellow, Stroke: strokeYellow},
		"component":       {Fill: fillGreen, Stroke: strokeGreen},
		"frontend":        {Fill: fillPurple, Stroke: strokePurple},
		"mobile":          {Fill: fillPurple, Stroke: strokePurple},
		"ui":              {Fill: fillPurple, Stroke: strokePurple},
		"external_system": {Fill: "#f5f5f5", Stroke: strokeGrey},
	},
	"c4": {
		"person":          {Fill: c4DarkBlue, Stroke: c4DarkBlue},
		"actor":           {Fill: c4DarkBlue, Stroke: c4DarkBlue},
		"system":          {Fill: c4Blue, Stroke: c4StrokeBlue},
		"service":         {Fill: c4Blue, Stroke: c4StrokeBlue},
		"container":       {Fill: c4Blue, Stroke: c4StrokeBlue},
		"database":        {Fill: c4LightBlue, Stroke: c4StrokeLightBlue},
		"datastore":       {Fill: c4LightBlue, Stroke: c4StrokeLightBlue},
		"cache":           {Fill: c4LightBlue, Stroke: c4StrokeLightBlue},
		"queue":           {Fill: strokeGrey, Stroke: "#666666"},
		"filestore":       {Fill: c4LightBlue, Stroke: c4StrokeLightBlue},
		"component":       {Fill: c4LightBlue, Stroke: c4StrokeLightBlue},
		"frontend":        {Fill: c4Blue, Stroke: c4StrokeBlue},
		"mobile":          {Fill: c4Blue, Stroke: c4StrokeBlue},
		"ui":              {Fill: c4Blue, Stroke: c4StrokeBlue},
		"external_system": {Fill: strokeGrey, Stroke: "#666666"},
	},
	"minimal": {
		"person":          {Fill: colorWhite, Stroke: strokeGrey},
		"actor":           {Fill: colorWhite, Stroke: strokeGrey},
		"system":          {Fill: colorWhite, Stroke: strokeGrey},
		"service":         {Fill: colorWhite, Stroke: strokeGrey},
		"container":       {Fill: colorWhite, Stroke: strokeGrey},
		"database":        {Fill: colorWhite, Stroke: strokeGrey},
		"datastore":       {Fill: colorWhite, Stroke: strokeGrey},
		"cache":           {Fill: colorWhite, Stroke: strokeGrey},
		"queue":           {Fill: colorWhite, Stroke: strokeGrey},
		"filestore":       {Fill: colorWhite, Stroke: strokeGrey},
		"component":       {Fill: colorWhite, Stroke: strokeGrey},
		"frontend":        {Fill: colorWhite, Stroke: strokeGrey},
		"mobile":          {Fill: colorWhite, Stroke: strokeGrey},
		"ui":              {Fill: colorWhite, Stroke: strokeGrey},
		"external_system": {Fill: colorWhite, Stroke: strokeGrey},
	},
	"dark": {
		"person":          {Fill: "#ffb74d", Stroke: "#ff8a00"},
		"actor":           {Fill: "#ffb74d", Stroke: "#ff8a00"},
		"system":          {Fill: fillCyan, Stroke: strokeCyan},
		"service":         {Fill: fillCyan, Stroke: strokeCyan},
		"container":       {Fill: fillCyan, Stroke: strokeCyan},
		"database":        {Fill: fillLightGreen, Stroke: strokeLightGreen},
		"datastore":       {Fill: fillLightGreen, Stroke: strokeLightGreen},
		"cache":           {Fill: fillLightGreen, Stroke: strokeLightGreen},
		"queue":           {Fill: "#e57373", Stroke: "#ef5350"},
		"filestore":       {Fill: fillLightGreen, Stroke: strokeLightGreen},
		"component":       {Fill: fillCyan, Stroke: strokeCyan},
		"frontend":        {Fill: fillViolet, Stroke: strokeViolet},
		"mobile":          {Fill: fillViolet, Stroke: strokeViolet},
		"ui":              {Fill: fillViolet, Stroke: strokeViolet},
		"external_system": {Fill: "#bbdefb", Stroke: "#64b5f6"},
	},
}

// DefaultStyle is the default visual preset.
const DefaultStyle = "default"

// ColorForKind returns the color style for a kind in a given preset.
// Falls back to default preset if not found.
func ColorForKind(preset, kind string) ColorStyle {
	if colors, ok := StylePresets[preset]; ok {
		if color, ok := colors[kind]; ok {
			return color
		}
	}
	// Fall back to default preset
	if colors, ok := StylePresets[DefaultStyle]; ok {
		if color, ok := colors[kind]; ok {
			return color
		}
	}
	// Ultimate fallback
	return ColorStyle{Fill: fillGreen, Stroke: strokeGreen}
}

// DefaultShapeConfig returns the shape config for a kind.
// Falls back to rounded rectangle if not found.
func DefaultShapeConfig(kind string) ShapeConfig {
	if cfg, ok := KindShapes[kind]; ok {
		return cfg
	}
	return ShapeConfig{Shape: shapeRounded, Width: 120, Height: 60}
}
