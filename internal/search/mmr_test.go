/*-------------------------------------------------------------------------
 *
 * pgEdge Natural Language Agent
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

package search

import (
	"testing"
)

func TestNewMMRSelector(t *testing.T) {
	tests := []struct {
		name           string
		lambda         float64
		expectedLambda float64
	}{
		{"normal value", 0.5, 0.5},
		{"max relevance", 1.0, 1.0},
		{"max diversity", 0.0, 0.0},
		{"negative clamped to 0", -0.5, 0.0},
		{"above 1 clamped to 1", 1.5, 1.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selector := NewMMRSelector(tt.lambda)
			if selector.lambda != tt.expectedLambda {
				t.Errorf("expected lambda=%f, got %f", tt.expectedLambda, selector.lambda)
			}
		})
	}
}

func TestMMRSelectChunks_EmptyInput(t *testing.T) {
	selector := NewMMRSelector(0.5)
	result := selector.SelectChunks([]ScoredChunk{}, 5)
	if len(result) != 0 {
		t.Errorf("expected empty result, got %d chunks", len(result))
	}
}

func TestMMRSelectChunks_LessThanMax(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunks := []ScoredChunk{
		{Text: "chunk 1", Score: 1.0},
		{Text: "chunk 2", Score: 0.8},
	}

	result := selector.SelectChunks(chunks, 5)
	if len(result) != 2 {
		t.Errorf("expected 2 chunks (all input), got %d", len(result))
	}
}

func TestMMRSelectChunks_LimitSelection(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunks := []ScoredChunk{
		{Text: "chunk 1", Score: 1.0},
		{Text: "chunk 2", Score: 0.9},
		{Text: "chunk 3", Score: 0.8},
		{Text: "chunk 4", Score: 0.7},
		{Text: "chunk 5", Score: 0.6},
	}

	result := selector.SelectChunks(chunks, 3)
	if len(result) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(result))
	}
}

func TestMMRSelectChunks_HighRelevance(t *testing.T) {
	// With lambda=1.0, should select purely by relevance score
	selector := NewMMRSelector(1.0)
	chunks := []ScoredChunk{
		{Text: "best match", Score: 1.0, SourceRowID: 1},
		{Text: "second best", Score: 0.8, SourceRowID: 2},
		{Text: "third best", Score: 0.6, SourceRowID: 3},
	}

	result := selector.SelectChunks(chunks, 2)
	if len(result) != 2 {
		t.Errorf("expected 2 chunks, got %d", len(result))
	}

	// With high lambda, should pick top scores
	if result[0].Text != "best match" {
		t.Errorf("expected first chunk to be 'best match', got %q", result[0].Text)
	}
}

func TestMMRSelectChunks_DiversitySelection(t *testing.T) {
	// With lambda=0.0, should maximize diversity
	selector := NewMMRSelector(0.0)

	// Create chunks with same row ID (similar) and different row IDs (diverse)
	chunks := []ScoredChunk{
		{Text: "postgresql query one", Score: 1.0, SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0},
		{Text: "postgresql query two", Score: 0.9, SourceRowID: 1, SourceColumn: "content", ChunkIndex: 1},
		{Text: "mysql database info", Score: 0.8, SourceRowID: 2, SourceColumn: "content", ChunkIndex: 0},
		{Text: "sqlite overview text", Score: 0.7, SourceRowID: 3, SourceColumn: "content", ChunkIndex: 0},
	}

	result := selector.SelectChunks(chunks, 2)
	if len(result) != 2 {
		t.Errorf("expected 2 chunks, got %d", len(result))
	}

	// With max diversity, should prefer chunks from different rows
	// After selecting first chunk (best score), second should be from different row
	selectedRows := make(map[interface{}]bool)
	for _, chunk := range result {
		selectedRows[chunk.SourceRowID] = true
	}

	// Should have selected from different rows for diversity
	if len(selectedRows) < 2 {
		t.Errorf("expected chunks from different rows, got %d unique rows", len(selectedRows))
	}
}

func TestMMRSelectChunks_ZeroMaxScore(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunks := []ScoredChunk{
		{Text: "chunk 1", Score: 0.0},
		{Text: "chunk 2", Score: 0.0},
	}

	result := selector.SelectChunks(chunks, 1)
	if len(result) != 1 {
		t.Errorf("expected 1 chunk, got %d", len(result))
	}
}

func TestDiversityScore_EmptySelected(t *testing.T) {
	selector := NewMMRSelector(0.5)
	candidate := ScoredChunk{Text: "test", SourceRowID: 1}

	score := selector.diversityScore(candidate, []ScoredChunk{})
	if score != 1.0 {
		t.Errorf("expected diversity=1.0 for empty selected, got %f", score)
	}
}

func TestDiversityScore_SameRow(t *testing.T) {
	selector := NewMMRSelector(0.5)
	candidate := ScoredChunk{
		Text:         "chunk 2",
		SourceRowID:  1,
		SourceColumn: "content",
		ChunkIndex:   1,
	}
	selected := []ScoredChunk{
		{Text: "chunk 1", SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0},
	}

	score := selector.diversityScore(candidate, selected)
	// Adjacent chunks from same row should have low diversity (high similarity)
	if score > 0.2 {
		t.Errorf("expected low diversity for adjacent same-row chunks, got %f", score)
	}
}

func TestDiversityScore_DifferentRows(t *testing.T) {
	selector := NewMMRSelector(0.5)
	candidate := ScoredChunk{
		Text:        "completely different topic about weather",
		SourceRowID: 2,
	}
	selected := []ScoredChunk{
		{Text: "postgresql database administration", SourceRowID: 1},
	}

	score := selector.diversityScore(candidate, selected)
	// Different rows with different content should have high diversity
	if score < 0.5 {
		t.Errorf("expected high diversity for different rows, got %f", score)
	}
}

func TestCalculateSimilarity_SameRowAdjacentChunks(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunk1 := ScoredChunk{SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0}
	chunk2 := ScoredChunk{SourceRowID: 1, SourceColumn: "content", ChunkIndex: 1}

	similarity := selector.calculateSimilarity(chunk1, chunk2)
	if similarity != 0.9 {
		t.Errorf("expected similarity=0.9 for adjacent chunks, got %f", similarity)
	}
}

func TestCalculateSimilarity_SameRowSameColumnDistant(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunk1 := ScoredChunk{SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0}
	chunk2 := ScoredChunk{SourceRowID: 1, SourceColumn: "content", ChunkIndex: 5}

	similarity := selector.calculateSimilarity(chunk1, chunk2)
	if similarity != 0.6 {
		t.Errorf("expected similarity=0.6 for distant same-column chunks, got %f", similarity)
	}
}

func TestCalculateSimilarity_SameRowDifferentColumns(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunk1 := ScoredChunk{SourceRowID: 1, SourceColumn: "title"}
	chunk2 := ScoredChunk{SourceRowID: 1, SourceColumn: "content"}

	similarity := selector.calculateSimilarity(chunk1, chunk2)
	if similarity != 0.5 {
		t.Errorf("expected similarity=0.5 for different columns same row, got %f", similarity)
	}
}

func TestCalculateSimilarity_DifferentRowsUsesJaccard(t *testing.T) {
	selector := NewMMRSelector(0.5)
	chunk1 := ScoredChunk{
		SourceRowID: 1,
		Text:        "postgresql database query",
	}
	chunk2 := ScoredChunk{
		SourceRowID: 2,
		Text:        "postgresql database administration",
	}

	similarity := selector.calculateSimilarity(chunk1, chunk2)
	// Should use Jaccard, common tokens: postgresql, database
	// Set1: {postgresql, database, query}
	// Set2: {postgresql, database, administration}
	// Intersection: 2, Union: 4
	// Expected: 2/4 = 0.5
	if similarity < 0.4 || similarity > 0.6 {
		t.Errorf("expected Jaccard similarity ~0.5, got %f", similarity)
	}
}

func TestJaccardSimilarity(t *testing.T) {
	selector := NewMMRSelector(0.5)

	tests := []struct {
		name      string
		text1     string
		text2     string
		expected  float64
		tolerance float64
	}{
		{
			name:      "identical texts",
			text1:     "hello world test",
			text2:     "hello world test",
			expected:  1.0,
			tolerance: 0.01,
		},
		{
			name:      "completely different",
			text1:     "hello world",
			text2:     "foo bar baz",
			expected:  0.0,
			tolerance: 0.01,
		},
		{
			name:      "partial overlap",
			text1:     "postgresql database query",
			text2:     "postgresql database admin",
			expected:  0.5, // 2 common out of 4 unique
			tolerance: 0.01,
		},
		{
			name:      "both empty",
			text1:     "",
			text2:     "",
			expected:  1.0,
			tolerance: 0.01,
		},
		{
			name:      "one empty",
			text1:     "hello world",
			text2:     "",
			expected:  0.0,
			tolerance: 0.01,
		},
		{
			name:      "superset",
			text1:     "hello",
			text2:     "hello world test",
			expected:  0.333, // 1/3
			tolerance: 0.01,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := selector.jaccardSimilarity(tt.text1, tt.text2)
			diff := result - tt.expected
			if diff < 0 {
				diff = -diff
			}
			if diff > tt.tolerance {
				t.Errorf("expected %f (±%f), got %f", tt.expected, tt.tolerance, result)
			}
		})
	}
}

func TestAbs(t *testing.T) {
	tests := []struct {
		input    int
		expected int
	}{
		{5, 5},
		{-5, 5},
		{0, 0},
		{-100, 100},
	}

	for _, tt := range tests {
		result := abs(tt.input)
		if result != tt.expected {
			t.Errorf("abs(%d): expected %d, got %d", tt.input, tt.expected, result)
		}
	}
}

func TestMMRBalancedSelection(t *testing.T) {
	// Test with typical lambda value (0.6)
	selector := NewMMRSelector(0.6)

	chunks := []ScoredChunk{
		// High score, will be selected first
		{Text: "postgresql database performance tuning guide", Score: 1.0, SourceRowID: 1},
		// Similar to first (same topic), should be penalized
		{Text: "postgresql database optimization tips", Score: 0.95, SourceRowID: 2},
		// Different topic, might get selected for diversity
		{Text: "mysql installation instructions", Score: 0.7, SourceRowID: 3},
		// Another postgresql topic
		{Text: "postgresql backup and recovery", Score: 0.6, SourceRowID: 4},
	}

	result := selector.SelectChunks(chunks, 3)

	if len(result) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(result))
	}

	// First should always be highest score
	if result[0].SourceRowID != 1 {
		t.Errorf("expected first chunk from row 1, got row %v", result[0].SourceRowID)
	}
}

func TestDiversityScore_MultipleSelectedUsesMaxSimilarity(t *testing.T) {
	selector := NewMMRSelector(0.6)

	selected := []ScoredChunk{
		{Text: "postgresql vacuum autovacuum tuning", SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0},
		{Text: "mysql replication cluster setup", SourceRowID: 3, SourceColumn: "content", ChunkIndex: 0},
	}

	// Exact text duplicate of selected[0], completely different from selected[1].
	// Standard MMR compares against max similarity across selected chunks, so
	// similarity is 1.0 and diversity must be 0.0.
	duplicateCandidate := ScoredChunk{
		Text:         "postgresql vacuum autovacuum tuning",
		SourceRowID:  2,
		SourceColumn: "content",
		ChunkIndex:   0,
	}
	if score := selector.diversityScore(duplicateCandidate, selected); score != 0.0 {
		t.Errorf("expected diversity=0.0 for duplicate of first selected chunk, got %f", score)
	}

	// Adjacent chunk from the same row as selected[0] (similarity 0.9),
	// completely different from selected[1] (similarity 0.0).
	adjacentSameRow := ScoredChunk{
		Text:         "additional notes on table bloat",
		SourceRowID:  1,
		SourceColumn: "content",
		ChunkIndex:   1,
	}
	score := selector.diversityScore(adjacentSameRow, selected)
	if score < 0.09 || score > 0.11 {
		t.Errorf("expected diversity~0.1 for adjacent chunk of selected row, got %f", score)
	}
}

func TestMMRSelectChunks_PreservesScoresAndPenalizesRedundancy(t *testing.T) {
	selector := NewMMRSelector(0.6)

	chunks := []ScoredChunk{
		{Text: "postgresql vacuum performance tuning", Score: 10.0, SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0},
		{Text: "postgresql vacuum performance tuning", Score: 9.0, SourceRowID: 2, SourceColumn: "content", ChunkIndex: 0},
		{Text: "mysql replication cluster setup", Score: 6.0, SourceRowID: 3, SourceColumn: "content", ChunkIndex: 0},
		{Text: "sqlite embedded storage engine", Score: 5.0, SourceRowID: 4, SourceColumn: "content", ChunkIndex: 0},
	}

	// Snapshot original scores to verify input slice is not mutated.
	origScores := []float64{10.0, 9.0, 6.0, 5.0}

	result := selector.SelectChunks(chunks, 3)
	if len(result) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(result))
	}

	wantIDs := []any{1, 3, 4}
	wantScores := []float64{10.0, 6.0, 5.0}
	for i := range wantIDs {
		if result[i].SourceRowID != wantIDs[i] {
			t.Errorf("result[%d].SourceRowID = %v, want %v", i, result[i].SourceRowID, wantIDs[i])
		}
		if result[i].Score != wantScores[i] {
			t.Errorf("result[%d].Score = %v, want %v", i, result[i].Score, wantScores[i])
		}
	}

	for i, want := range origScores {
		if chunks[i].Score != want {
			t.Errorf("input chunks[%d].Score mutated to %v, want %v", i, chunks[i].Score, want)
		}
	}
}

func TestMMRSelectChunks_SameRowRedundancyAfterThird(t *testing.T) {
	selector := NewMMRSelector(0.6)

	chunks := []ScoredChunk{
		{Text: "postgresql vacuum internals", Score: 10.0, SourceRowID: 1, SourceColumn: "content", ChunkIndex: 0},
		{Text: "autovacuum worker thresholds", Score: 9.0, SourceRowID: 1, SourceColumn: "content", ChunkIndex: 1},
		{Text: "mysql binlog format", Score: 6.0, SourceRowID: 2, SourceColumn: "content", ChunkIndex: 0},
		{Text: "sqlite wal checkpoints", Score: 5.0, SourceRowID: 3, SourceColumn: "content", ChunkIndex: 0},
	}

	result := selector.SelectChunks(chunks, 3)
	if len(result) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(result))
	}

	// Row 1 chunk 1 has similarity 0.9 with row 1 chunk 0, so row 3 (similarity 0.0)
	// should be selected third with its own original score.
	wantIDs := []any{1, 2, 3}
	wantScores := []float64{10.0, 6.0, 5.0}
	for i := range wantIDs {
		if result[i].SourceRowID != wantIDs[i] {
			t.Errorf("result[%d].SourceRowID = %v, want %v", i, result[i].SourceRowID, wantIDs[i])
		}
		if result[i].Score != wantScores[i] {
			t.Errorf("result[%d].Score = %v, want %v", i, result[i].Score, wantScores[i])
		}
	}
}

func TestMMRSelectChunks_EdgeCases(t *testing.T) {
	t.Run("nil input", func(t *testing.T) {
		selector := NewMMRSelector(0.6)
		result := selector.SelectChunks(nil, 3)
		if len(result) != 0 {
			t.Errorf("expected empty result for nil input, got %d", len(result))
		}
	})

	t.Run("zero maxChunks", func(t *testing.T) {
		selector := NewMMRSelector(0.6)
		chunks := []ScoredChunk{
			{Text: "chunk one", Score: 5.0, SourceRowID: 1},
			{Text: "chunk two", Score: 3.0, SourceRowID: 2},
		}
		result := selector.SelectChunks(chunks, 0)
		if len(result) != 0 {
			t.Errorf("expected 0 chunks when maxChunks=0, got %d", len(result))
		}
	})

	t.Run("unsorted input preserves exact scores", func(t *testing.T) {
		selector := NewMMRSelector(1.0)
		chunks := []ScoredChunk{
			{Text: "low score", Score: 0.7, SourceRowID: 1},
			{Text: "high score", Score: 3.0, SourceRowID: 2},
			{Text: "mid score", Score: 1.5, SourceRowID: 3},
		}
		result := selector.SelectChunks(chunks, 2)
		if len(result) != 2 {
			t.Fatalf("expected 2 chunks, got %d", len(result))
		}
		if result[0].SourceRowID != 2 || result[0].Score != 3.0 {
			t.Errorf("result[0] = (row %v, score %v), want (row 2, score 3.0)", result[0].SourceRowID, result[0].Score)
		}
		if result[1].SourceRowID != 3 || result[1].Score != 1.5 {
			t.Errorf("result[1] = (row %v, score %v), want (row 3, score 1.5)", result[1].SourceRowID, result[1].Score)
		}
	})
}
