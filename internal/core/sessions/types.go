package sessions

// CurrentDocumentPoint selects the current incarnation of a document.
func CurrentDocumentPoint() DocumentPoint { return DocumentPoint{Current: true} }

// DocumentPointAt selects the incarnation of a document as of seq.
func DocumentPointAt(seq Seq) DocumentPoint { return DocumentPoint{Seq: seq} }
