// Package layout arranges the elements of every page of a draw.io diagram.
//
// Each page is laid out on its own, from what is on that page: the element
// cells (nested ones inside their container or boundary) and the connectors
// between them. The model is not needed, and elements keep their size.
package layout

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
)

// Options controls LayoutDocument.
type Options struct {
	Algorithm      string // "hierarchical" (default; the only one)
	RankDir        string // "TB" (top-to-bottom, default) or "LR" (left-to-right)
	PreservePinned bool   // leave elements marked bausteinsicht-pinned=true (and what is inside them) alone
	View           string // lay out only the page of this view (its key, or the page ID "view-<key>"); empty means every page
}

// Report says what LayoutDocument did.
type Report struct {
	Pages    int // pages laid out
	Elements int // elements positioned
	Pinned   int // pinned elements left where they were
}

const (
	defaultWidth  = 160.0
	defaultHeight = 60.0
	nodeGap       = 40.0 // between elements of one layer
	layerGap      = 80.0 // between layers
	startX        = 40.0
	startY        = 70.0 // leaves room for the back-navigation button
	containerPadX = 20.0 // inside a container or boundary
	containerPadY = 20.0
	containerHead = 80.0 // room for the container's own label
	minContainerW = 300.0
	minContainerH = 200.0
	infoBoxGap    = 80.0 // between the content and the metadata box / legend, as sync places them
)

// node is an element cell on a page.
type node struct {
	id       string // draw.io cell ID
	geom     *etree.Element
	parent   string
	w, h     float64
	x, y     float64
	pinned   bool
	children []*node
}

type edge struct{ from, to string }

// AlgorithmHierarchical is the layered layout, the only algorithm so far.
const AlgorithmHierarchical = "hierarchical"

// LayoutDocument lays out the pages of doc.
func LayoutDocument(doc *drawio.Document, opts Options) (Report, error) {
	if opts.Algorithm == "" {
		opts.Algorithm = AlgorithmHierarchical
	}
	if opts.Algorithm != AlgorithmHierarchical {
		return Report{}, fmt.Errorf("unknown layout algorithm %q: use %s", opts.Algorithm, AlgorithmHierarchical)
	}
	if opts.RankDir == "" {
		opts.RankDir = "TB"
	}
	if opts.RankDir != "TB" && opts.RankDir != "LR" {
		return Report{}, fmt.Errorf("unknown rank direction %q: use TB or LR", opts.RankDir)
	}

	var report Report
	found := false
	for _, page := range doc.Pages() {
		if opts.View != "" && !isPageOfView(page, opts.View) {
			continue
		}
		found = true
		elements, pinned := layoutPage(page, opts)
		if elements > 0 {
			report.Pages++
		}
		report.Elements += elements
		report.Pinned += pinned
	}
	if opts.View != "" && !found {
		return report, fmt.Errorf("view %q not found in the diagram; views: %s", opts.View, viewKeysOf(doc))
	}
	return report, nil
}

// viewPagePrefix starts the ID of the page of a view ("view-<key>").
const viewPagePrefix = "view-"

// isPageOfView reports whether the page is the one of the view that is named
// by its key or by the ID of its page.
func isPageOfView(page *drawio.Page, view string) bool {
	return page.ID() == viewPagePrefix+view || page.ID() == view
}

// viewKeysOf lists the keys of the views that the diagram has a page for.
func viewKeysOf(doc *drawio.Document) string {
	var keys []string
	for _, page := range doc.Pages() {
		if key, ok := strings.CutPrefix(page.ID(), viewPagePrefix); ok {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return "(none)"
	}
	return strings.Join(keys, ", ")
}

// layoutPage lays out one page and returns the number of positioned and of
// pinned elements.
func layoutPage(page *drawio.Page, opts Options) (positioned, pinned int) {
	root := page.Root()
	if root == nil {
		return 0, 0
	}
	// Make the text cells hold their text first: the shapes may have to grow,
	// and the layout places them by their size (#718).
	for _, obj := range page.FindAllElements() {
		page.FitElementText(obj)
	}
	byID, top := readNodes(root)
	pl := &pageLayout{byID: byID, edges: readEdges(page), opts: opts}
	pl.place(top, true)

	for _, n := range byID {
		if !n.pinned || !opts.PreservePinned {
			writeGeometry(n)
		}
	}
	moveInfoBoxes(root)
	clearWaypoints(page)
	// The connectors of opposite directions lose their separate routes with the
	// waypoints; give them new ones for the new positions (#717).
	page.SeparateOppositeConnectors()
	return pl.positioned, pl.pinned
}

// pageLayout is the state of laying out the nodes of one page, level by level.
type pageLayout struct {
	byID       map[string]*node
	edges      []edge
	opts       Options
	positioned int
	pinned     int
}

// place arranges one level of nodes (the page itself, or the children of a
// container) and returns the size of the area they cover.
func (pl *pageLayout) place(level []*node, isPage bool) (w, h float64) {
	movable := pl.movable(level)
	// Containers first: their size depends on what is inside them.
	for _, n := range movable {
		if len(n.children) > 0 {
			cw, ch := pl.place(n.children, false)
			n.w = maxFloat(cw+2*containerPadX, minContainerW)
			n.h = maxFloat(ch+containerHead+containerPadY, minContainerH)
		}
	}
	originX, originY := containerPadX, containerHead
	if isPage {
		originX, originY = startX, startY
	}
	w, h = arrange(movable, levelEdges(movable, pl.byID, pl.edges), pl.opts.RankDir, originX, originY)
	pl.positioned += len(movable)
	return w, h
}

// movable returns the nodes of a level that the layout may move, and counts the
// pinned ones that it leaves where they are.
func (pl *pageLayout) movable(level []*node) []*node {
	movable := make([]*node, 0, len(level))
	for _, n := range level {
		if n.pinned && pl.opts.PreservePinned {
			pl.pinned++
			continue
		}
		movable = append(movable, n)
	}
	return movable
}

// readNodes collects the element cells of a page (objects with a
// bausteinsicht_id) and builds their nesting. top are the cells that sit
// directly on the page.
func readNodes(root *etree.Element) (byID map[string]*node, top []*node) {
	byID = make(map[string]*node)
	var order []*node
	for _, obj := range root.ChildElements() {
		if obj.Tag != "object" || obj.SelectAttr("bausteinsicht_id") == nil {
			continue
		}
		n := &node{id: obj.SelectAttrValue("id", ""),
			pinned: obj.SelectAttrValue("bausteinsicht-pinned", "") == "true"}
		if cell := obj.SelectElement("mxCell"); cell != nil {
			n.parent = cell.SelectAttrValue("parent", "")
			n.geom = cell.SelectElement("mxGeometry")
		}
		if n.id == "" || n.geom == nil {
			continue
		}
		n.w = attrFloat(n.geom, "width", defaultWidth)
		n.h = attrFloat(n.geom, "height", defaultHeight)
		byID[n.id] = n
		order = append(order, n)
	}
	sort.Slice(order, func(i, j int) bool { return order[i].id < order[j].id })
	for _, n := range order {
		if p, ok := byID[n.parent]; ok {
			p.children = append(p.children, n)
		} else {
			top = append(top, n)
		}
	}
	return byID, top
}

func readEdges(page *drawio.Page) []edge {
	var edges []edge
	for _, c := range page.FindAllConnectors() {
		from, to := c.SelectAttrValue("source", ""), c.SelectAttrValue("target", "")
		if from != "" && to != "" {
			edges = append(edges, edge{from, to})
		}
	}
	return edges
}

// levelEdges maps connector ends to the elements of one level: an end that is
// nested inside one of them counts as that element, so a connector into a
// boundary's child becomes a connector to the boundary on the outer level.
func levelEdges(level []*node, byID map[string]*node, edges []edge) []edge {
	in := make(map[string]bool, len(level))
	for _, n := range level {
		in[n.id] = true
	}
	ancestor := func(id string) string {
		for guard := 0; guard < 64; guard++ {
			if in[id] {
				return id
			}
			n, ok := byID[id]
			if !ok {
				return ""
			}
			id = n.parent
		}
		return ""
	}
	seen := make(map[edge]bool)
	var result []edge
	for _, e := range edges {
		from, to := ancestor(e.from), ancestor(e.to)
		if from == "" || to == "" || from == to || seen[edge{from, to}] {
			continue
		}
		seen[edge{from, to}] = true
		result = append(result, edge{from, to})
	}
	return result
}

// arrange places the nodes of one level in layers and returns the size of the
// area they cover, measured from (originX, originY).
func arrange(nodes []*node, edges []edge, rankDir string, originX, originY float64) (w, h float64) {
	if len(nodes) == 0 {
		return 0, 0
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].id < nodes[j].id })
	layers := orderLayers(assignLayers(nodes, edges), edges)

	ax := axes{horizontal: rankDir == "LR"}
	layerCross := make([]float64, len(layers))
	maxCross := 0.0
	for i, layer := range layers {
		layerCross[i] = ax.layerExtent(layer)
		maxCross = maxFloat(maxCross, layerCross[i])
	}

	rank := 0.0
	for i, layer := range layers {
		rank += ax.placeLayer(layer, rank, (maxCross-layerCross[i])/2, originX, originY) + layerGap
	}
	rank -= layerGap
	if ax.horizontal {
		return rank, maxCross
	}
	return maxCross, rank
}

// axes tells along which axis the layers run: the extent along it (rank) and
// across it (the position in a layer) of a node depend on the direction.
type axes struct{ horizontal bool }

func (a axes) rankSize(n *node) float64 {
	if a.horizontal {
		return n.w
	}
	return n.h
}

func (a axes) crossSize(n *node) float64 {
	if a.horizontal {
		return n.h
	}
	return n.w
}

// layerExtent is the width of a layer across the rank axis: its nodes and the gaps.
func (a axes) layerExtent(layer []*node) float64 {
	extent := 0.0
	for j, n := range layer {
		if j > 0 {
			extent += nodeGap
		}
		extent += a.crossSize(n)
	}
	return extent
}

// placeLayer positions the nodes of one layer at the given rank and offset
// across it, and returns the extent of the layer along the rank axis.
func (a axes) placeLayer(layer []*node, rank, cross, originX, originY float64) float64 {
	rankMax := 0.0
	for _, n := range layer {
		if a.horizontal {
			n.x, n.y = originX+rank, originY+cross
		} else {
			n.x, n.y = originX+cross, originY+rank
		}
		cross += a.crossSize(n) + nodeGap
		rankMax = maxFloat(rankMax, a.rankSize(n))
	}
	return rankMax
}

// assignLayers puts every node on the layer after its latest predecessor
// (longest path). Edges that close a cycle are dropped first: the nodes are
// walked in ID order along the connectors, and an edge back to a node that is
// still being walked is the one that closes the cycle. Because the walk starts
// with the smallest ID, the result does not depend on the order of the cells.
func assignLayers(nodes []*node, edges []edge) [][]*node {
	preds := acyclicPredecessors(nodes, edges)

	depth := make(map[string]int)
	var depthOf func(id string) int
	depthOf = func(id string) int {
		if d, ok := depth[id]; ok {
			return d
		}
		d := 0
		for _, p := range preds[id] {
			d = maxInt(d, depthOf(p)+1)
		}
		depth[id] = d
		return d
	}
	maxDepth := 0
	for _, n := range nodes {
		maxDepth = maxInt(maxDepth, depthOf(n.id))
	}
	layers := make([][]*node, maxDepth+1)
	for _, n := range nodes { // already sorted by ID
		layers[depth[n.id]] = append(layers[depth[n.id]], n)
	}
	return layers
}

// acyclicPredecessors returns, for every node, the nodes with an edge to it
// after the edges that close a cycle are dropped (see assignLayers).
func acyclicPredecessors(nodes []*node, edges []edge) map[string][]string {
	out := make(map[string][]string)
	for _, e := range edges {
		out[e.from] = append(out[e.from], e.to)
	}
	for id := range out {
		sort.Strings(out[id])
	}

	const (
		walking = 1
		done    = 2
	)
	state := make(map[string]int)
	preds := make(map[string][]string)
	var walk func(id string)
	walk = func(id string) {
		state[id] = walking
		for _, to := range out[id] {
			if state[to] == walking {
				continue // closes a cycle
			}
			preds[to] = append(preds[to], id)
			if state[to] == 0 {
				walk(to)
			}
		}
		state[id] = done
	}
	for _, n := range nodes {
		if state[n.id] == 0 {
			walk(n.id)
		}
	}
	return preds
}

// orderLayers reduces crossings with a few barycenter sweeps. Ties keep the ID
// order, so the result is the same on every run.
func orderLayers(layers [][]*node, edges []edge) [][]*node {
	neighbours := make(map[string][]string)
	for _, e := range edges {
		neighbours[e.from] = append(neighbours[e.from], e.to)
		neighbours[e.to] = append(neighbours[e.to], e.from)
	}
	s := &layerSweeper{layers: layers, neighbours: neighbours, index: make(map[string]int)}
	s.reindex()
	for pass := 0; pass < 2; pass++ {
		for i := 1; i < len(layers); i++ {
			s.sweep(i-1, i)
		}
		for i := len(layers) - 2; i >= 0; i-- {
			s.sweep(i+1, i)
		}
	}
	return layers
}

// layerSweeper holds the state of the barycenter sweeps of orderLayers.
type layerSweeper struct {
	layers     [][]*node
	neighbours map[string][]string
	index      map[string]int // position of every node in its layer
}

func (s *layerSweeper) reindex() {
	for _, layer := range s.layers {
		for i, n := range layer {
			s.index[n.id] = i
		}
	}
}

// sweep orders the nodes of layer moving by the mean position of their
// neighbours in the fixed layer; a node without neighbours keeps its place.
func (s *layerSweeper) sweep(fixed, moving int) {
	inFixed := make(map[string]bool)
	for _, n := range s.layers[fixed] {
		inFixed[n.id] = true
	}
	bary := make(map[string]float64)
	for i, n := range s.layers[moving] {
		bary[n.id] = float64(i)
		sum, cnt := 0.0, 0
		for _, nb := range s.neighbours[n.id] {
			if inFixed[nb] {
				sum += float64(s.index[nb])
				cnt++
			}
		}
		if cnt > 0 {
			bary[n.id] = sum / float64(cnt)
		}
	}
	sort.SliceStable(s.layers[moving], func(a, b int) bool {
		return bary[s.layers[moving][a].id] < bary[s.layers[moving][b].id]
	})
	s.reindex()
}

// writeGeometry writes a node's position and size back to the cell. Nested
// cells get coordinates relative to their container, as draw.io expects.
func writeGeometry(n *node) {
	n.geom.CreateAttr("x", fmt.Sprintf("%.0f", n.x))
	n.geom.CreateAttr("y", fmt.Sprintf("%.0f", n.y))
	n.geom.CreateAttr("width", fmt.Sprintf("%.0f", n.w))
	n.geom.CreateAttr("height", fmt.Sprintf("%.0f", n.h))
}

// clearWaypoints drops the stored waypoints of every connector: they belong to
// the old positions, and without them draw.io routes the connectors again.
func clearWaypoints(page *drawio.Page) {
	for _, c := range page.FindAllConnectors() {
		geom := c.SelectElement("mxGeometry")
		if geom == nil {
			continue
		}
		for _, arr := range geom.SelectElements("Array") {
			if arr.SelectAttrValue("as", "") == "points" {
				geom.RemoveChild(arr)
			}
		}
	}
}

func attrFloat(e *etree.Element, name string, fallback float64) float64 {
	if v, err := strconv.ParseFloat(e.SelectAttrValue(name, ""), 64); err == nil && v > 0 {
		return v
	}
	return fallback
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// moveInfoBoxes puts the metadata box, the legend and the doc-link icon row of
// the view below the content of the page, like the sync places them at the
// first run: x, width and height stay, y is the bottom of the content plus
// infoBoxGap. These cells carry no bausteinsicht_id, so the layout does not
// treat them as elements (#772).
func moveInfoBoxes(root *etree.Element) {
	bottom, boxes := contentBottomAndInfoBoxes(root)
	if len(boxes) == 0 || bottom == 0 {
		return
	}
	y := bottom + infoBoxGap
	// The view's doc-link icons hang on the metadata box: they move with it.
	shift := 0.0
	for _, g := range boxes {
		if obj := g.Parent().Parent(); obj != nil && strings.HasPrefix(obj.SelectAttrValue("id", ""), "metadata-") {
			shift = y - number(g, "y")
		}
	}
	for _, g := range boxes {
		g.CreateAttr("y", strconv.FormatFloat(y, 'f', 0, 64))
	}
	for _, obj := range root.ChildElements() {
		if !strings.HasPrefix(obj.SelectAttrValue("id", ""), "doclink-view-") {
			continue
		}
		if geom := cellGeometry(obj); geom != nil {
			geom.CreateAttr("y", strconv.FormatFloat(number(geom, "y")+shift, 'f', 0, 64))
		}
	}
}

// contentBottomAndInfoBoxes returns the bottom edge of the lowest cell of the
// page that is not an info box or a doc-link icon of the view, and the geometry
// of the info boxes (metadata box and legend).
func contentBottomAndInfoBoxes(root *etree.Element) (bottom float64, boxes []*etree.Element) {
	for _, obj := range root.ChildElements() {
		cell := obj
		if obj.Tag == "object" {
			cell = obj.SelectElement("mxCell")
		}
		if cell == nil || cell.SelectAttrValue("vertex", "") != "1" || cell.SelectAttrValue("parent", "") != "1" {
			continue
		}
		geom := cell.SelectElement("mxGeometry")
		if geom == nil {
			continue
		}
		id := obj.SelectAttrValue("id", "")
		switch {
		case strings.HasPrefix(id, "metadata-") || strings.HasPrefix(id, "legend-"):
			boxes = append(boxes, geom)
		case strings.HasPrefix(id, "doclink-view-"):
		default:
			bottom = maxFloat(bottom, number(geom, "y")+number(geom, "height"))
		}
	}
	return bottom, boxes
}

// cellGeometry returns the geometry of the cell of obj (an object wrapper or a
// bare cell), or nil.
func cellGeometry(obj *etree.Element) *etree.Element {
	cell := obj
	if obj.Tag == "object" {
		cell = obj.SelectElement("mxCell")
	}
	if cell == nil {
		return nil
	}
	return cell.SelectElement("mxGeometry")
}

// number reads a numeric attribute of a geometry element (0 if it is missing).
func number(geom *etree.Element, name string) float64 {
	v, err := strconv.ParseFloat(geom.SelectAttrValue(name, "0"), 64)
	if err != nil {
		return 0
	}
	return v
}
