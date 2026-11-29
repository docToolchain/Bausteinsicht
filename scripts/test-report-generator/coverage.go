package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// parseCoverageFile reads a Go coverage.out file and extracts coverage per package
func parseCoverageFile(path string) (map[string]*CoverageInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open coverage file: %w", err)
	}
	defer file.Close()

	coverage := make(map[string]*CoverageInfo)
	scanner := bufio.NewScanner(file)

	// Skip mode line (first line is "mode: <mode>")
	if !scanner.Scan() {
		return coverage, nil
	}

	// Parse coverage lines: "path/to/package/file:startLine.startCol,endLine.endCol numStmt count"
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}

		// Extract package from file path
		filePath := parts[0]
		pkg := extractPackage(filePath)

		stmtCount, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}

		count, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}

		if coverage[pkg] == nil {
			coverage[pkg] = &CoverageInfo{
				Package: pkg,
			}
		}

		coverage[pkg].StmtTotal += stmtCount
		if count > 0 {
			coverage[pkg].StmtCovered += stmtCount
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan coverage file: %w", err)
	}

	// Calculate coverage percentages and identify low coverage
	for _, info := range coverage {
		if info.StmtTotal > 0 {
			info.Coverage = float64(info.StmtCovered) * 100 / float64(info.StmtTotal)
			info.IsLowCoverage = info.Coverage < 80
		}
	}

	return coverage, nil
}

// extractPackage extracts the Go package name from a file path
// Examples:
//
//	github.com/docToolchain/Bausteinsicht/internal/sync/forward.go -> github.com/docToolchain/Bausteinsicht/internal/sync
//	github.com/docToolchain/Bausteinsicht/cmd/bausteinsicht/root.go -> github.com/docToolchain/Bausteinsicht/cmd/bausteinsicht
func extractPackage(filePath string) string {
	if idx := strings.LastIndex(filePath, "/"); idx != -1 {
		return filePath[:idx]
	}
	return filePath
}

// CoverageBlock represents one instrumented block from coverage.out
type CoverageBlock struct {
	StartLine int `json:"start_line"`
	StartCol  int `json:"start_col"`
	EndLine   int `json:"end_line"`
	EndCol    int `json:"end_col"`
	NumStmt   int `json:"num_stmt"`
	Count     int `json:"count"`
}

// FileCoverage holds per-file coverage: block list + aggregated stats
type FileCoverage struct {
	ImportPath  string          `json:"import_path"`
	LocalPath   string          `json:"local_path"`
	StmtTotal   int             `json:"stmt_total"`
	StmtCovered int             `json:"stmt_covered"`
	Coverage    float64         `json:"coverage"`
	Blocks      []CoverageBlock `json:"blocks"`
	SourceLines []string        `json:"source_lines,omitempty"`
}

// CoverageDetails holds file-level coverage information
type CoverageDetails struct {
	Files      map[string]*FileCoverage `json:"files"`
	ModuleName string                   `json:"module_name"`
}

// parseCoverageFileDetailed parses coverage.out and returns both package and file-level coverage
func parseCoverageFileDetailed(path, sourceRoot string) (map[string]*CoverageInfo, *CoverageDetails, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open coverage file: %w", err)
	}
	defer file.Close()

	pkgCoverage := make(map[string]*CoverageInfo)
	fileCoverage := make(map[string]*FileCoverage)
	scanner := bufio.NewScanner(file)

	// Skip mode line
	if !scanner.Scan() {
		return pkgCoverage, &CoverageDetails{Files: fileCoverage}, nil
	}

	// Read module name once
	moduleName, _ := readModuleName(sourceRoot)

	for scanner.Scan() {
		b, ok := parseCoverageBlockLine(scanner.Text())
		if !ok {
			continue
		}
		pkg := extractPackage(b.importPath)
		if pkgCoverage[pkg] == nil {
			pkgCoverage[pkg] = &CoverageInfo{Package: pkg}
		}
		addBlock(&pkgCoverage[pkg].StmtTotal, &pkgCoverage[pkg].StmtCovered, b.block)

		if fileCoverage[b.importPath] == nil {
			fileCoverage[b.importPath] = &FileCoverage{
				ImportPath: b.importPath,
				LocalPath:  resolveModulePath(b.importPath, sourceRoot, moduleName),
			}
		}
		fc := fileCoverage[b.importPath]
		addBlock(&fc.StmtTotal, &fc.StmtCovered, b.block)
		fc.Blocks = append(fc.Blocks, b.block)
	}

	finishCoverage(pkgCoverage, fileCoverage)
	return pkgCoverage, &CoverageDetails{Files: fileCoverage, ModuleName: moduleName}, nil
}

// finishCoverage embeds the source lines of every file and calculates the
// percentages of the packages (a package under 80% is a low coverage one) and files.
func finishCoverage(pkgCoverage map[string]*CoverageInfo, fileCoverage map[string]*FileCoverage) {
	for _, fc := range fileCoverage {
		if sourceLines := readSourceLines(fc.LocalPath); sourceLines != nil {
			fc.SourceLines = sourceLines
		}
		if fc.StmtTotal > 0 {
			fc.Coverage = float64(fc.StmtCovered) * 100 / float64(fc.StmtTotal)
		}
	}
	for _, info := range pkgCoverage {
		if info.StmtTotal > 0 {
			info.Coverage = float64(info.StmtCovered) * 100 / float64(info.StmtTotal)
			info.IsLowCoverage = info.Coverage < 80
		}
	}
}

// addBlock counts the statements of a block, and as covered if it was run.
func addBlock(total, covered *int, b CoverageBlock) {
	*total += b.NumStmt
	if b.Count > 0 {
		*covered += b.NumStmt
	}
}

// coverageLine is one parsed line of a coverage profile.
type coverageLine struct {
	importPath string
	block      CoverageBlock
}

// parseCoverageBlockLine parses "path/file.go:startLine.col,endLine.col numStmt count";
// ok is false for a line that has another form.
func parseCoverageBlockLine(line string) (coverageLine, bool) {
	parts := strings.Fields(line)
	if len(parts) < 3 {
		return coverageLine{}, false
	}
	locParts := strings.Split(parts[0], ":")
	if len(locParts) != 2 {
		return coverageLine{}, false
	}
	rangeParts := strings.Split(locParts[1], ",")
	if len(rangeParts) != 2 {
		return coverageLine{}, false
	}
	startParts := strings.Split(rangeParts[0], ".")
	endParts := strings.Split(rangeParts[1], ".")
	if len(startParts) != 2 || len(endParts) != 2 {
		return coverageLine{}, false
	}

	var b CoverageBlock
	b.StartLine, _ = strconv.Atoi(startParts[0])
	b.StartCol, _ = strconv.Atoi(startParts[1])
	b.EndLine, _ = strconv.Atoi(endParts[0])
	b.EndCol, _ = strconv.Atoi(endParts[1])
	b.NumStmt, _ = strconv.Atoi(parts[1])
	b.Count, _ = strconv.Atoi(parts[2])
	return coverageLine{importPath: locParts[0], block: b}, true
}

// readModuleName reads the module name from go.mod
func readModuleName(searchDir string) (string, error) {
	dir := searchDir
	for {
		gomodPath := filepath.Join(dir, "go.mod")
		if data, err := os.ReadFile(gomodPath); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "module ") {
					return strings.TrimSpace(strings.TrimPrefix(line, "module ")), nil
				}
			}
		}
		parentDir := filepath.Dir(dir)
		if parentDir == dir {
			break
		}
		dir = parentDir
	}
	return "", fmt.Errorf("go.mod not found")
}

// resolveModulePath converts an import path to a filesystem path
func resolveModulePath(importPath, searchDir, moduleName string) string {
	if moduleName == "" {
		return ""
	}
	if !strings.HasPrefix(importPath, moduleName) {
		return ""
	}
	relPath := strings.TrimPrefix(importPath, moduleName+"/")
	// Convert forward slashes (from coverage.out) to OS-specific separators
	relPath = filepath.FromSlash(relPath)
	return filepath.Join(searchDir, relPath)
}

// readSourceLines reads a source file and returns lines (1-indexed, index 0 = "")
func readSourceLines(localPath string) []string {
	if localPath == "" {
		return nil
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil
	}
	lines := []string{""} // index 0 empty for 1-based indexing
	for _, line := range strings.Split(string(data), "\n") {
		lines = append(lines, line)
	}
	return lines
}

// htmlEscapeCode escapes HTML special chars in source code
func htmlEscapeCode(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

// buildLineCoverageMap builds a map of line -> coverage status ("covered"/"uncovered"/"")
func buildLineCoverageMap(blocks []CoverageBlock, totalLines int) []string {
	status := make([]string, totalLines+1) // 1-indexed
	for _, block := range blocks {
		for lineNum := block.StartLine; lineNum <= block.EndLine; lineNum++ {
			if lineNum < len(status) {
				if block.Count > 0 {
					status[lineNum] = "covered"
				} else if status[lineNum] != "covered" {
					status[lineNum] = "uncovered"
				}
			}
		}
	}
	return status
}
