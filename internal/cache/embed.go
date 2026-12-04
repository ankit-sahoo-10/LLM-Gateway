package cache

import (
	"hash/fnv"
	"math"
	"regexp"
	"strings"
)

// Vector is a sparse, L2-normalized vector: dimension -> weight.
type Vector map[uint32]float64

// Embedder turns text into a vector. HashEmbedder is the built-in local
// one; a real embedding model can be plugged in behind the same interface.
type Embedder interface {
	Embed(text string) Vector
}

// HashEmbedder hashes word unigrams and bigrams into a fixed number of
// dimensions (the "hashing trick"). It needs no model or API call, catches
// rewordings that share most words ("what's the capital of France" vs
// "capital of france?"), and is cheap enough to run on every request.
type HashEmbedder struct {
	Dims uint32
}

var wordRE = regexp.MustCompile(`[a-z0-9]+`)

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "is": true, "are": true, "was": true, "were": true, "be": true,
	"of": true, "to": true, "in": true, "on": true, "for": true, "and": true, "or": true, "with": true,
	"what": true, "whats": true, "s": true, "me": true, "please": true, "can": true, "you": true,
	"tell": true, "do": true, "does": true, "i": true, "it": true, "this": true, "that": true,
}

func normalizeWords(text string) []string {
	raw := wordRE.FindAllString(strings.ToLower(text), -1)
	words := raw[:0]
	for _, w := range raw {
		if stopWords[w] {
			continue
		}
		// Crude plural folding: "cities" -> "city", "apples" -> "apple".
		switch {
		case len(w) > 4 && strings.HasSuffix(w, "ies"):
			w = w[:len(w)-3] + "y"
		case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
			w = w[:len(w)-1]
		}
		words = append(words, w)
	}
	return words
}

func (h HashEmbedder) Embed(text string) Vector {
	dims := h.Dims
	if dims == 0 {
		dims = 1024
	}
	words := normalizeWords(text)
	v := Vector{}
	add := func(feature string, weight float64) {
		f := fnv.New32a()
		_, _ = f.Write([]byte(feature))
		v[f.Sum32()%dims] += weight
	}
	for i, w := range words {
		add(w, 1)
		if i > 0 {
			add(words[i-1]+" "+w, 0.5)
		}
	}
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	if norm == 0 {
		return v
	}
	norm = math.Sqrt(norm)
	for k := range v {
		v[k] /= norm
	}
	return v
}

// Cosine returns the cosine similarity of two normalized vectors.
func Cosine(a, b Vector) float64 {
	if len(a) > len(b) {
		a, b = b, a
	}
	var dot float64
	for k, x := range a {
		dot += x * b[k]
	}
	return dot
}
