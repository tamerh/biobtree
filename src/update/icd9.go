package update

import (
	"biobtree/pbuf"
	"bufio"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pquerna/ffjson/ffjson"
)

// icd9 ingests ICD-9-CM diagnosis codes (CMS v32, frozen 2014, public domain)
// and the 2018 GEM crosswalk to ICD-10-CM. One entry per code, keyed by the
// conventional dotted form (001.0, E800.0, V10.3); the CMS compact form is kept
// as both an attribute and a text-search alias. GEM mappings become
// icd9 -> icd10cm xrefs with the 5-char GEM indicator as evidence and the
// approximate/exact flag as relationship.
type icd9 struct {
	source string
	d      *DataUpdate
}

// canonicalICD9 renders the conventional dotted ICD-9-CM form from the CMS
// compact code. E-codes take the dot after four characters (E8000 -> E800.0),
// everything else after three (0010 -> 001.0, V103 -> V10.3).
func canonicalICD9(codeCompact string) string {
	c := strings.ToUpper(strings.TrimSpace(codeCompact))
	c = strings.ReplaceAll(c, ".", "")
	if len(c) <= 3 {
		return c
	}
	if strings.HasPrefix(c, "E") {
		return c[:4] + "." + c[4:]
	}
	return c[:3] + "." + c[3:]
}

func icd9Parent(dotted string) string {
	if len(dotted) <= 3 {
		return ""
	}
	return strings.TrimRight(dotted[:len(dotted)-1], ".")
}

func (i *icd9) check(err error, operation string) {
	checkWithContext(err, i.source, operation)
}

func (i *icd9) update() {
	defer i.d.wg.Done()

	startTime := time.Now()
	log.Println("ICD9: Starting diagnosis-code processing...")

	sourceID := config.Dataconf[i.source]["id"]
	path := config.Dataconf[i.source]["path"]
	testLimit := config.GetTestLimit(i.source)
	if config.IsTestMode() {
		log.Printf("ICD9: [TEST MODE] processing up to %d codes", testLimit)
	}

	br, gz, ftpFile, client, localFile, _, err := getDataReaderNew(i.source, "", "", path)
	i.check(err, "opening ICD-9-CM descriptions")
	defer closeReaders(gz, ftpFile, client, localFile)

	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 1024*1024), 4*1024*1024)

	known := make(map[string]bool, 16000)
	var saved, skipped int64
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			skipped++
			continue
		}
		compact := strings.ToUpper(strings.TrimSpace(cols[0]))
		dotted := canonicalICD9(compact)
		attr := &pbuf.Icd9Attr{
			Code:        dotted,
			CodeCompact: compact,
			Description: strings.TrimSpace(cols[1]),
		}
		if len(cols) > 2 {
			attr.ShortDescription = strings.TrimSpace(cols[2])
		}
		if attr.Description == "" {
			attr.Description = attr.ShortDescription
		}
		attr.ParentCode = icd9Parent(dotted)

		b, merr := ffjson.Marshal(attr)
		if merr != nil {
			log.Printf("ICD9: marshal %s: %v", dotted, merr)
			continue
		}
		i.d.addProp3(dotted, sourceID, b)
		known[dotted] = true
		if compact != dotted {
			i.d.addXref(compact, textLinkID, dotted, i.source, true)
		}
		if attr.Description != "" {
			phrases := []string{attr.Description}
			if attr.ShortDescription != "" && attr.ShortDescription != attr.Description {
				phrases = append(phrases, attr.ShortDescription)
			}
			i.d.indexSearchText(i.source, textLinkID, dotted, phrases, 4, isOntologyStopWord)
		}
		saved++
		if testLimit > 0 && saved >= int64(testLimit) {
			log.Printf("ICD9: [TEST MODE] reached limit of %d codes", testLimit)
			break
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("ICD9: read error: %v", err)
	}

	// GEM crosswalk: icd9 -> icd10cm. Test mode still loads the full crosswalk:
	// it is tiny (25k lines) and lets a limited build show real links.
	gemMapped := i.loadGEM(sourceID, known)
	atomic.AddUint64(&i.d.totalParsedEntry, uint64(saved))
	log.Printf("ICD9: saved %d codes (%d GEM links), skipped %d (%.2fs)",
		saved, gemMapped, skipped, time.Since(startTime).Seconds())
	i.d.progChan <- &progressInfo{dataset: i.source, done: true}
}

func (i *icd9) loadGEM(sourceID string, known map[string]bool) int64 {
	gemPath := config.Dataconf[i.source]["gemPath"]
	if gemPath == "" {
		log.Println("ICD9: no gemPath configured; skipping ICD-10-CM crosswalk")
		return 0
	}
	br, gz, ftpFile, client, localFile, _, err := getDataReaderNew(i.source, "", "", gemPath)
	if err != nil {
		log.Printf("ICD9: GEM unavailable: %v", err)
		return 0
	}
	defer closeReaders(gz, ftpFile, client, localFile)

	codeSet := icd10CodeSet()
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 0, 1024*1024), 4*1024*1024)
	var n int64
	for scanner.Scan() {
		cols := strings.Split(scanner.Text(), "\t")
		if len(cols) < 2 {
			continue
		}
		src := canonicalICD9(cols[0])
		if !known[src] {
			continue // retired/source code absent from the v32 table
		}
		tgt := canonicalICD10(cols[1])
		if codeSet != nil && !codeSet[tgt] {
			continue // target not in the ICD-10-CM table
		}
		flags := ""
		if len(cols) > 2 {
			flags = strings.TrimSpace(cols[2])
		}
		rel := "exact"
		if strings.HasPrefix(flags, "1") {
			rel = "approximate"
		}
		i.d.addXrefFull(src, sourceID, tgt, "icd10cm", false, flags, rel)
		n++
	}
	if err := scanner.Err(); err != nil {
		log.Printf("ICD9: GEM read error: %v", err)
	}
	return n
}
