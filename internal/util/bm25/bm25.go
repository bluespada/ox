// Package bm25 provides BM25S-style eager sparse lexical search and realtime
// candidate reranking over the same corpus statistics.
package bm25

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// Default BM25 parameters.
const (
	DefaultK1 = 1.2
	DefaultB  = 0.75
)

// ErrInvalidOptions reports non-finite or out-of-range BM25 parameters.
var ErrInvalidOptions = errors.New("bm25: invalid options")

// Options configure BM25 scoring. Zero fields use the defaults.
type Options struct {
	K1 float64
	B  float64
}

// DefaultOptions returns the default BM25 parameters.
func DefaultOptions() Options {
	return Options{K1: DefaultK1, B: DefaultB}
}

func (o Options) withDefaults() (Options, error) {
	if o.K1 == 0 {
		o.K1 = DefaultK1
	} else if !(o.K1 > 0) || math.IsInf(o.K1, 0) {
		return Options{}, fmt.Errorf("%w: k1 must be finite and positive", ErrInvalidOptions)
	}
	if o.B == 0 {
		o.B = DefaultB
	} else if !(o.B >= 0 && o.B <= 1) {
		return Options{}, fmt.Errorf("%w: b must be in [0, 1]", ErrInvalidOptions)
	}
	return o, nil
}

// Document is one searchable text with a caller-supplied identifier.
type Document struct {
	ID   string
	Text string
}

// Result is one ranked document.
type Result struct {
	ID    string
	Score float64
}

type posting struct {
	doc   int32
	score float64
}

type bucket struct {
	term  string
	start int32
	count int32
	idf   float64
}

type scored struct {
	doc   int
	score float64
}

type scratch struct {
	scores  []float64
	touched []int
	items   []scored
	terms   []string
}

type rerankScratch struct {
	terms  []string
	unique []string
	slots  []int
	idfs   []float64
	counts []int
	items  []scored
}

var (
	searchScratchPool sync.Pool
	rerankScratchPool sync.Pool
)

// Index holds eager per-term document scores in hash buckets. It is safe for
// concurrent searches and reranks.
type Index struct {
	ids      []string
	k1       float64
	b        float64
	docCount int
	avgdl    float64
	buckets  []bucket
	postings []posting
}

// New builds an index with eager sparse scores for every term-document pair.
func New(docs []Document, opts Options) (*Index, error) {
	opts, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(docs))
	totalTokens := 0
	for i := range docs {
		ids[i] = docs[i].ID
		totalTokens += countTokens(docs[i].Text)
	}
	avgdl := 1.0
	if len(docs) > 0 && totalTokens > 0 {
		avgdl = float64(totalTokens) / float64(len(docs))
	}
	tableSize := 1
	for tableSize <= totalTokens {
		tableSize <<= 1
	}
	idx := &Index{
		ids:      ids,
		k1:       opts.K1,
		b:        opts.B,
		docCount: len(docs),
		avgdl:    avgdl,
		buckets:  make([]bucket, tableSize),
	}
	var tokens [64]string
	for i := range docs {
		list := appendTokens(tokens[:0], docs[i].Text)
		slices.Sort(list)
		for j := 0; j < len(list); {
			term := list[j]
			end := j + 1
			for end < len(list) && list[end] == term {
				end++
			}
			idx.bucketFor(term).count++
			j = end
		}
	}
	totalPairs := 0
	for bi := range idx.buckets {
		b := &idx.buckets[bi]
		if b.term == "" {
			continue
		}
		b.start = int32(totalPairs)
		totalPairs += int(b.count)
		b.idf = idx.idf(int(b.count))
	}
	idx.postings = make([]posting, totalPairs)
	for i := range docs {
		list := appendTokens(tokens[:0], docs[i].Text)
		slices.Sort(list)
		dl := len(list)
		for j := 0; j < len(list); {
			term := list[j]
			end := j + 1
			for end < len(list) && list[end] == term {
				end++
			}
			b := idx.bucketFor(term)
			idx.postings[b.start] = posting{
				doc:   int32(i),
				score: idx.weight(b.idf, end-j, dl),
			}
			b.start++
			j = end
		}
	}
	for bi := range idx.buckets {
		idx.buckets[bi].start -= idx.buckets[bi].count
	}
	return idx, nil
}

func (i *Index) bucketFor(term string) *bucket {
	mask := uint64(len(i.buckets) - 1)
	slot := hashTerm(term) & mask
	for {
		b := &i.buckets[slot]
		if b.term == "" {
			b.term = term
			return b
		}
		if b.term == term {
			return b
		}
		slot = (slot + 1) & mask
	}
}

func (i *Index) findBucket(term string) (bucket, bool) {
	mask := uint64(len(i.buckets) - 1)
	slot := hashTerm(term) & mask
	for {
		b := i.buckets[slot]
		if b.term == "" {
			return bucket{}, false
		}
		if b.term == term {
			return b, true
		}
		slot = (slot + 1) & mask
	}
}

func hashTerm(term string) uint64 {
	hash := uint64(14695981039346656037)
	for i := range len(term) {
		hash ^= uint64(term[i])
		hash *= 1099511628211
	}
	return hash
}

// Len returns the number of indexed documents.
func (i *Index) Len() int {
	if i == nil {
		return 0
	}
	return i.docCount
}

// Search sums eagerly scored postings for query terms and returns the top-k
// matches ordered by score, with ties broken by document order.
func (i *Index) Search(query string, topK int) []Result {
	if i == nil || topK <= 0 || i.docCount == 0 {
		return nil
	}
	sc, _ := searchScratchPool.Get().(*scratch)
	if sc == nil {
		sc = &scratch{
			scores:  make([]float64, i.docCount),
			touched: make([]int, 0, i.docCount),
			items:   make([]scored, 0, i.docCount),
		}
	}
	terms := appendTokens(sc.terms[:0], query)
	sc.terms = terms
	if len(terms) == 0 {
		searchScratchPool.Put(sc)
		return nil
	}
	if cap(sc.scores) < i.docCount {
		sc.scores = make([]float64, i.docCount)
	} else {
		sc.scores = sc.scores[:i.docCount]
	}
	scores := sc.scores
	touched := sc.touched[:0]
	for _, term := range terms {
		b, ok := i.findBucket(term)
		if !ok {
			continue
		}
		end := b.start + b.count
		for p := b.start; p < end; p++ {
			entry := i.postings[p]
			doc := int(entry.doc)
			if scores[doc] == 0 {
				touched = append(touched, doc)
			}
			scores[doc] += entry.score
		}
	}
	if len(touched) == 0 {
		sc.touched = touched
		searchScratchPool.Put(sc)
		return nil
	}
	items := sc.items[:0]
	for _, doc := range touched {
		items = append(items, scored{doc: doc, score: scores[doc]})
	}
	k := min(topK, len(items))
	selectTop(items, k)
	results := make([]Result, k)
	for j := range k {
		results[j] = Result{ID: i.ids[items[j].doc], Score: items[j].score}
	}
	for _, doc := range touched {
		scores[doc] = 0
	}
	sc.touched = touched[:0]
	sc.items = items[:0]
	searchScratchPool.Put(sc)
	return results
}

// Rerank scores caller-supplied candidates at query time against the index's
// corpus statistics, without requiring candidates to be indexed.
func (i *Index) Rerank(query string, candidates []Document, topK int) []Result {
	if i == nil || topK <= 0 || len(candidates) == 0 {
		return nil
	}
	sc, _ := rerankScratchPool.Get().(*rerankScratch)
	if sc == nil {
		sc = &rerankScratch{}
	}
	terms := appendTokens(sc.terms[:0], query)
	sc.terms = terms
	if len(terms) == 0 {
		rerankScratchPool.Put(sc)
		return nil
	}
	unique := sc.unique[:0]
	slots := sc.slots[:0]
	for _, term := range terms {
		slot := slices.Index(unique, term)
		if slot < 0 {
			slot = len(unique)
			unique = append(unique, term)
		}
		slots = append(slots, slot)
	}
	idfs := sc.idfs[:0]
	for _, term := range unique {
		idfs = append(idfs, i.idf(i.docFreq(term)))
	}
	sc.unique = unique
	sc.slots = slots
	sc.idfs = idfs
	counts := sc.counts[:0]
	for range len(unique) {
		counts = append(counts, 0)
	}
	items := sc.items[:0]
	for ci := range candidates {
		clear(counts)
		dl := scanQueryFreq(candidates[ci].Text, unique, counts)
		if dl == 0 {
			continue
		}
		score := 0.0
		for ti := range terms {
			if tf := counts[slots[ti]]; tf > 0 {
				score += i.weight(idfs[slots[ti]], tf, dl)
			}
		}
		if score > 0 {
			items = append(items, scored{doc: ci, score: score})
		}
	}
	sc.counts = counts
	if len(items) == 0 {
		sc.items = items[:0]
		rerankScratchPool.Put(sc)
		return nil
	}
	k := min(topK, len(items))
	selectTop(items, k)
	results := make([]Result, k)
	for j := range k {
		results[j] = Result{ID: candidates[items[j].doc].ID, Score: items[j].score}
	}
	sc.items = items[:0]
	rerankScratchPool.Put(sc)
	return results
}

func (i *Index) docFreq(term string) int {
	b, ok := i.findBucket(term)
	if !ok {
		return 0
	}
	return int(b.count)
}

func (i *Index) idf(df int) float64 {
	n := float64(i.docCount)
	return math.Log(1 + (n-float64(df)+0.5)/(float64(df)+0.5))
}

func (i *Index) weight(idf float64, tf, dl int) float64 {
	norm := i.k1 * (1 - i.b + i.b*float64(dl)/i.avgdl)
	return idf * (float64(tf) * (i.k1 + 1)) / (float64(tf) + norm)
}

func compareScored(a, b scored) int {
	if a.score != b.score {
		if a.score > b.score {
			return -1
		}
		return 1
	}
	if a.doc < b.doc {
		return -1
	}
	if a.doc > b.doc {
		return 1
	}
	return 0
}

func selectTop(items []scored, k int) {
	if k < len(items) {
		quickSelect(items, k)
	}
	slices.SortFunc(items[:k], compareScored)
}

func quickSelect(items []scored, k int) {
	lo, hi := 0, len(items)-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		items[mid], items[hi] = items[hi], items[mid]
		pivot := items[hi]
		store := lo
		for j := lo; j < hi; j++ {
			if compareScored(items[j], pivot) < 0 {
				items[store], items[j] = items[j], items[store]
				store++
			}
		}
		items[store], items[hi] = items[hi], items[store]
		if k == store {
			return
		}
		if k < store {
			hi = store - 1
		} else {
			lo = store + 1
		}
	}
}

// Tokenize lowercases text and returns runs of Unicode word characters that
// are at least two characters long, matching BM25S's default token pattern.
func Tokenize(text string) []string {
	count := countTokens(text)
	if count == 0 {
		return nil
	}
	return appendTokens(make([]string, 0, count), text)
}

func countTokens(text string) int {
	for i := range len(text) {
		if text[i] >= 0x80 {
			return countUnicodeTokens(text)
		}
	}
	count := 0
	run := 0
	for i := range len(text) {
		if isASCIIWord(text[i]) {
			run++
			continue
		}
		if run >= 2 {
			count++
		}
		run = 0
	}
	if run >= 2 {
		count++
	}
	return count
}

func countUnicodeTokens(text string) int {
	count := 0
	length := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			length++
			continue
		}
		if length >= 2 {
			count++
		}
		length = 0
	}
	if length >= 2 {
		count++
	}
	return count
}

func appendTokens(dst []string, text string) []string {
	hasUpper := false
	for i := range len(text) {
		c := text[i]
		if c >= 0x80 {
			return appendUnicodeTokens(dst, text)
		}
		if c >= 'A' && c <= 'Z' {
			hasUpper = true
		}
	}
	if hasUpper {
		text = strings.ToLower(text)
	}
	start := -1
	for i := range len(text) {
		c := text[i]
		if isASCIIWord(c) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= 2 {
			dst = append(dst, text[start:i])
		}
		start = -1
	}
	if start >= 0 && len(text)-start >= 2 {
		dst = append(dst, text[start:])
	}
	return dst
}

func isASCIIWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func scanQueryFreq(text string, unique []string, counts []int) int {
	dl, ok := scanASCIIQueryFreq(text, unique, counts)
	if ok {
		return dl
	}
	clear(counts)
	return scanUnicodeQueryFreq(text, unique, counts)
}

func scanASCIIQueryFreq(text string, unique []string, counts []int) (int, bool) {
	for i := range len(text) {
		if text[i] >= 0x80 {
			return 0, false
		}
	}
	start := -1
	dl := 0
	for i := range len(text) {
		if isASCIIWord(text[i]) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= 2 {
			dl++
			matchASCIIFoldToken(text[start:i], unique, counts)
		}
		start = -1
	}
	if start >= 0 && len(text)-start >= 2 {
		dl++
		matchASCIIFoldToken(text[start:], unique, counts)
	}
	return dl, true
}

func matchASCIIFoldToken(token string, unique []string, counts []int) {
	for ui, term := range unique {
		if equalFoldASCII(token, term) {
			counts[ui]++
			return
		}
	}
}

func equalFoldASCII(token, term string) bool {
	if len(token) != len(term) {
		return false
	}
	for i := range len(token) {
		c := token[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != term[i] {
			return false
		}
	}
	return true
}

func scanUnicodeQueryFreq(text string, unique []string, counts []int) int {
	text = strings.ToLower(text)
	start := -1
	length := 0
	dl := 0
	for bytePos, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			if start < 0 {
				start = bytePos
				length = 0
			}
			length++
			continue
		}
		if start >= 0 && length >= 2 {
			dl++
			matchToken(text[start:bytePos], unique, counts)
		}
		start = -1
	}
	if start >= 0 && length >= 2 {
		dl++
		matchToken(text[start:], unique, counts)
	}
	return dl
}

func matchToken(token string, unique []string, counts []int) {
	for ui, term := range unique {
		if token == term {
			counts[ui]++
			return
		}
	}
}

func appendUnicodeTokens(dst []string, text string) []string {
	text = strings.ToLower(text)
	start := -1
	length := 0
	for pos, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			if start < 0 {
				start = pos
				length = 0
			}
			length++
			continue
		}
		if start >= 0 && length >= 2 {
			dst = append(dst, text[start:pos])
		}
		start = -1
	}
	if start >= 0 && length >= 2 {
		dst = append(dst, text[start:])
	}
	return dst
}
