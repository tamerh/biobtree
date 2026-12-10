package update

import (
	"biobtree/pbuf"
	"bufio"
	"compress/gzip"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pquerna/ffjson/ffjson"
)

// icd10 ingests the ICD-10-CM code table (CMS/CDC, public domain). One entry
// per code, keyed by the conventional dotted form (E11.9); the compact
// order-file form (E119) is kept as a text-search alias and in the attributes.
// Rows with billable=0 are category/header codes and are stored too, because
// MONDO and Orphanet cross-reference some of them.
type icd10 struct {
	source string
	d      *DataUpdate
}

// canonicalICD10 renders the conventional dotted ICD-10-CM form. The CMS files
// are undotted (E119); the dot goes after the third character once a code is
// longer than three characters. Codes already containing a dot are normalised.
func canonicalICD10(codeCompact string) string {
	c := strings.ToUpper(strings.TrimSpace(codeCompact))
	c = strings.ReplaceAll(c, ".", "")
	if len(c) <= 3 {
		return c
	}
	return c[:3] + "." + c[3:]
}

// icd10Parent is the code with its last character removed (E11.9 -> E11,
// S72.001A -> S72.001). ICD-10-CM's hierarchy is prefix-based, so this is the
// enclosing category for every code longer than three characters.
func icd10Parent(dotted string) string {
	if len(dotted) <= 3 {
		return ""
	}
	parent := strings.TrimRight(dotted[:len(dotted)-1], ".")
	if len(parent) <= 3 {
		return parent // A00.0 -> A00; the 3-char category is the top level
	}
	return parent
}

var (
	icd10SetOnce sync.Once
	icd10Set     map[string]bool
)

// icd10CodeSet returns the set of canonical ICD-10-CM codes present in the
// prepared CMS table, or nil when the table is unavailable. MONDO and Orphanet
// use it to avoid emitting xrefs to WHO-only codes and ranges that have no
// icd10cm entry (they would be dangling edges).
func icd10CodeSet() map[string]bool {
	icd10SetOnce.Do(func() {
		props, ok := config.Dataconf["icd10cm"]
		if !ok {
			return
		}
		path := props["path"]
		if path == "" {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			log.Printf("ICD10: code-set unavailable (%v); ICD xrefs not filtered", err)
			return
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			return
		}
		defer zr.Close()
		set := make(map[string]bool, 100000)
		sc := bufio.NewScanner(zr)
		sc.Buffer(make([]byte, 0, 1024*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				continue
			}
			if tab := strings.IndexByte(line, '\t'); tab > 0 {
				set[canonicalICD10(line[:tab])] = true
			}
		}
		icd10Set = set
	})
	return icd10Set
}

func (i *icd10) check(err error, operation string) {
	checkWithContext(err, i.source, operation)
}

func (i *icd10) update() {
	defer i.d.wg.Done()

	startTime := time.Now()
	log.Println("ICD10: Starting order-file processing...")

	sourceID := config.Dataconf[i.source]["id"]
	path := config.Dataconf[i.source]["path"]
	testLimit := config.GetTestLimit(i.source)
	if config.IsTestMode() {
		log.Printf("ICD10: [TEST MODE] processing up to %d codes", testLimit)
	}

	br, gz, ftpFile, client, localFile, _, err := getDataReaderNew(i.source, "", "", path)
	i.check(err, "opening ICD-10-CM order file")
	defer closeReaders(gz, ftpFile, client, localFile)

	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 1024*1024), 4*1024*1024)

	var saved, billableCount, skipped int64
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 4 {
			skipped++
			continue
		}
		compact := strings.ToUpper(strings.TrimSpace(cols[0]))
		if compact == "" {
			skipped++
			continue
		}
		dotted := canonicalICD10(compact)

		attr := &pbuf.Icd10Attr{
			Code:             dotted,
			CodeCompact:      compact,
			Description:      strings.TrimSpace(cols[3]),
			ShortDescription: strings.TrimSpace(cols[2]),
			Billable:         strings.TrimSpace(cols[1]) == "1",
			ParentCode:       icd10Parent(dotted),
		}
		attr.Header = !attr.Billable
		if attr.Billable {
			billableCount++
		}
		if attr.Description == "" {
			attr.Description = attr.ShortDescription
		}

		b, merr := ffjson.Marshal(attr)
		if merr != nil {
			log.Printf("ICD10: marshal %s: %v", dotted, merr)
			continue
		}
		i.d.addProp3(dotted, sourceID, b)

		// Undotted query alias (clinicians type E11.9; registries/UKB files
		// carry E119). Both forms must resolve to the same entry.
		if compact != dotted {
			i.d.addXref(compact, textLinkID, dotted, i.source, true)
		}
		// Description words are searchable so "cholera" finds A00/A000.
		if attr.Description != "" {
			phrases := []string{attr.Description}
			if attr.ShortDescription != "" && attr.ShortDescription != attr.Description {
				phrases = append(phrases, attr.ShortDescription)
			}
			i.d.indexSearchText(i.source, textLinkID, dotted, phrases, 4, isOntologyStopWord)
		}

		saved++
		if testLimit > 0 && saved >= int64(testLimit) {
			log.Printf("ICD10: [TEST MODE] reached limit of %d codes", testLimit)
			break
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("ICD10: read error: %v", err)
	}

	atomic.AddUint64(&i.d.totalParsedEntry, uint64(saved))
	log.Printf("ICD10: saved %d codes (%d billable, %d header), skipped %d (%.2fs)",
		saved, billableCount, saved-billableCount, skipped, time.Since(startTime).Seconds())
	i.d.progChan <- &progressInfo{dataset: i.source, done: true}
}
