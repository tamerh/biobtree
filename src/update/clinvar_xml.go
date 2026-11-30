package update

import (
	"biobtree/pbuf"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pquerna/ffjson/ffjson"
	xmlparser "github.com/tamerh/xml-stream-parser"
)

type clinvarXML struct {
	source string
	d      *DataUpdate
	// proteinByTranscript caches transcript → RefSeq protein accession. Without
	// it the parser does one LMDB lookup per variant-with-transcript (millions);
	// transcripts repeat, so the unique set is ~100k.
	proteinByTranscript map[string]string
}

// proteinAccessionFor resolves the RefSeq protein accession of a transcript,
// returning "" when the transcript has none. Cached; a miss is cached too.
func (c *clinvarXML) proteinAccessionFor(transcript string, refseqID uint32) string {
	if c.proteinByTranscript == nil {
		c.proteinByTranscript = make(map[string]string)
	}
	key := stripRefSeqVersion(transcript)
	if v, ok := c.proteinByTranscript[key]; ok {
		return v
	}
	acc := ""
	if full, err := c.d.lookupFullEntry(key, refseqID); err == nil && full != nil {
		if a := full.GetRefseq(); a != nil {
			acc = a.ProteinAccession
		}
	}
	c.proteinByTranscript[key] = acc
	return acc
}

// selectPrimaryGene picks the gene a ClinVar variant is actually in, from a
// GeneList that may hold several overlapping loci. Priority:
//  1. the gene whose Symbol appears in the HGVS VariationName —
//     "NM_006941.4(SOX10):..." names SOX10, ClinVar's canonical/preferred gene;
//  2. the submitter-asserted gene (Source="submitted") over a computed overlap
//     (Source="calculated");
//  3. a gene flagged RelationshipType="within single gene";
//  4. the first gene (the historical behaviour) as a last resort.
//
// This both lands the variant on the correct gene and stops the overlapping
// neighbour from collecting variants that aren't its own. Returns nil only when
// the list is empty.
func selectPrimaryGene(genes []xmlparser.XMLElement, variationName string) *xmlparser.XMLElement {
	switch len(genes) {
	case 0:
		return nil
	case 1:
		return &genes[0]
	}
	nameSym := geneSymbolFromVariationName(variationName)
	var submitted, singleGene *xmlparser.XMLElement
	for i := range genes {
		g := &genes[i]
		if nameSym != "" && strings.EqualFold(g.Attrs["Symbol"], nameSym) {
			return g
		}
		if submitted == nil && g.Attrs["Source"] == "submitted" {
			submitted = g
		}
		if singleGene == nil && g.Attrs["RelationshipType"] == "within single gene" {
			singleGene = g
		}
	}
	if submitted != nil {
		return submitted
	}
	if singleGene != nil {
		return singleGene
	}
	return &genes[0]
}

// geneSymbolFromVariationName extracts the gene symbol ClinVar embeds in a
// variant's HGVS name — the first parenthesised token:
// "NM_006941.4(SOX10):c.565G>T (p.Glu189Ter)" -> "SOX10". Returns "" when there
// is no such token (e.g. cytogenetic / CNV names). The caller trusts the result
// only when it matches a Symbol already in the GeneList, so a stray capture
// (e.g. "chr22:...") is harmless.
func geneSymbolFromVariationName(name string) string {
	open := strings.IndexByte(name, '(')
	if open < 0 {
		return ""
	}
	rest := name[open+1:]
	closeIdx := strings.IndexByte(rest, ')')
	if closeIdx < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:closeIdx])
}

// parseIntOrZero converts string to int32, returning 0 for empty or invalid input
func parseIntOrZero(s string) int32 {
	if s == "" || s == "-" {
		return 0
	}
	val, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0
	}
	return int32(val)
}

// Helper for context-aware error checking
func (c *clinvarXML) check(err error, operation string) {
	checkWithContext(err, c.source, operation)
}

// Main update entry point
func (c *clinvarXML) update() {
	defer c.d.wg.Done()

	log.Println("ClinVar XML: Starting data processing...")
	startTime := time.Now()

	// Test mode support
	testLimit := config.GetTestLimit(c.source)
	var idLogFile *os.File
	if config.IsTestMode() {
		idLogFile = openIDLogFile(config.TestRefDir, c.source+"_ids.txt")
		if idLogFile != nil {
			defer idLogFile.Close()
		}
		log.Printf("ClinVar XML: [TEST MODE] Processing up to %d variants", testLimit)
	}

	// Process VCV XML file
	c.parseAndSaveVCVFile(testLimit, idLogFile)

	log.Printf("ClinVar XML: Processing complete (%.2fs)", time.Since(startTime).Seconds())

	// Signal completion to progress handler so status is updated from "processing" to "processed"
	c.d.progChan <- &progressInfo{dataset: c.source, done: true}
}

// parseAndSaveVCVFile processes the ClinVar VCV XML file using streaming parser
func (c *clinvarXML) parseAndSaveVCVFile(testLimit int, idLogFile *os.File) {
	// Build file URL from config path (which is now a full FTP URL)
	// Convert ftp:// to https:// for NCBI (supports HTTPS access)
	basePath := config.Dataconf[c.source]["path"]
	if strings.HasPrefix(basePath, "ftp://") {
		basePath = "https://" + strings.TrimPrefix(basePath, "ftp://")
	}
	filePath := basePath + config.Dataconf[c.source]["xmlFile"]

	log.Printf("ClinVar XML: Downloading from %s", filePath)

	// Open file (handles both HTTP and local files)
	br, gz, ftpFile, client, localFile, _, err := getDataReaderNew(c.source, "", "", filePath)
	c.check(err, "opening ClinVar VCV XML file")
	defer closeReaders(gz, ftpFile, client, localFile)

	sourceID := config.Dataconf[c.source]["id"]

	// Create XML stream parser for VariationArchive elements
	parser := xmlparser.NewXMLParser(br, "VariationArchive")

	var processedCount int
	var previous int64

	// Stream through VariationArchive elements
	for variation := range streamChecked(parser, "clinvar") {

		// Progress tracking
		elapsed := int64(time.Since(c.d.start).Seconds())
		if elapsed > previous+c.d.progInterval {
			kbytesPerSecond := int64(parser.TotalReadSize) / elapsed / 1024
			previous = elapsed
			c.d.progChan <- &progressInfo{dataset: c.source, currentKBPerSec: kbytesPerSecond}
		}

		// Extract VariationID from attributes
		variationID, ok := variation.Attrs["VariationID"]
		if !ok || variationID == "" {
			continue
		}

		// Test mode: log ID and check limit
		if idLogFile != nil {
			idLogFile.WriteString(variationID + "\n")
		}

		processedCount++
		if testLimit > 0 && processedCount >= testLimit {
			log.Printf("ClinVar XML: [TEST MODE] Reached limit of %d variants, stopping", testLimit)
			break
		}

		// Build ClinvarAttr from XML element
		attr := c.buildClinvarAttr(variation)

		// Create cross-references
		c.createXrefs(variation, variationID, sourceID, &attr)

		// Marshal and save
		val, err := ffjson.Marshal(&attr)
		if err != nil {
			log.Printf("ClinVar XML: Error marshaling variant %s: %v", variationID, err)
			continue
		}

		c.d.addProp3(variationID, sourceID, val)
	}

	log.Printf("ClinVar XML: Processed %d variants", processedCount)
}

// buildClinvarAttr extracts variant data from VariationArchive XML element
func (c *clinvarXML) buildClinvarAttr(variation *xmlparser.XMLElement) pbuf.ClinvarAttr {
	attr := pbuf.ClinvarAttr{}

	// Basic identifiers from attributes
	attr.VariationId = variation.Attrs["VariationID"]
	attr.Name = variation.Attrs["VariationName"]
	attr.Type = variation.Attrs["VariationType"]

	// Get ClassifiedRecord
	if classifiedRecords := variation.Childs["ClassifiedRecord"]; classifiedRecords != nil && len(classifiedRecords) > 0 {
		classified := classifiedRecords[0]

		// SimpleAllele information
		if simpleAlleles := classified.Childs["SimpleAllele"]; simpleAlleles != nil && len(simpleAlleles) > 0 {
			allele := simpleAlleles[0]

			attr.AlleleId = allele.Attrs["AlleleID"]

			// Variant type
			if varType := allele.Childs["VariantType"]; varType != nil && len(varType) > 0 {
				attr.Type = varType[0].InnerText
			}

			// Legacy/alternative variant names ("EX3-4DEL", "IVS5AS, 5-BP DEL,
			// NT361-5"). They are not in HGVSlist but are what older literature and
			// lab reports use, so keep them for search/matching. The Type attribute
			// is usually absent at the variant level (the assertion-level copies use
			// Type="NonHGVS"), so accept any non-empty name here.
			if otherNames := allele.Childs["OtherNameList"]; otherNames != nil && len(otherNames) > 0 {
				for _, other := range otherNames[0].Childs["Name"] {
					if n := strings.TrimSpace(other.InnerText); n != "" {
						attr.OtherNames = append(attr.OtherNames, n)
					}
				}
			}

			// GeneList — a variant may list several genes when it sits in a region
			// of overlapping loci. ClinVar often lists a computed-overlap neighbour
			// BEFORE the real gene (e.g. POLR2F "calculated" before SOX10 "submitted"
			// for NM_006941.4(SOX10):...), so taking the first gene files the variant
			// under the wrong HGNC id — and starves the correct gene of its variants.
			// Select the primary gene instead (HGVS-named gene, else submitter-asserted).
			if genes := allele.Childs["GeneList"]; genes != nil && len(genes) > 0 {
				if gene := selectPrimaryGene(genes[0].Childs["Gene"], attr.Name); gene != nil {
					if geneID := gene.Attrs["GeneID"]; geneID != "" {
						attr.GeneId = geneID
					}
					if symbol := gene.Attrs["Symbol"]; symbol != "" {
						attr.GeneSymbol = symbol
					}
					if hgncID := gene.Attrs["HGNC_ID"]; hgncID != "" {
						attr.HgncId = hgncID
					}
				}
			}

			// Location (prefer GRCh38)
			if locations := allele.Childs["Location"]; locations != nil {
				for _, location := range locations {
					if seqLocs := location.Childs["SequenceLocation"]; seqLocs != nil {
						for _, seqLoc := range seqLocs {
							assembly := seqLoc.Attrs["Assembly"]

							// Prefer GRCh38, but accept GRCh37 if no GRCh38
							if assembly == "GRCh38" || (attr.Assembly == "" && assembly == "GRCh37") {
								attr.Assembly = assembly
								attr.Chromosome = seqLoc.Attrs["Chr"]
								attr.Start = parseIntOrZero(seqLoc.Attrs["start"])
								attr.Stop = parseIntOrZero(seqLoc.Attrs["stop"])
								// ClinVar's VCV XML carries VCF-normalized alleles + position under
								// the *VCF attributes; the plain referenceAllele/alternateAllele are
								// present on only ~2% of records. Prefer VCF, fall back to plain.
								if v := seqLoc.Attrs["referenceAlleleVCF"]; v != "" {
									attr.ReferenceAllele = v
								} else {
									attr.ReferenceAllele = seqLoc.Attrs["referenceAllele"]
								}
								if v := seqLoc.Attrs["alternateAlleleVCF"]; v != "" {
									attr.AlternateAllele = v
								} else {
									attr.AlternateAllele = seqLoc.Attrs["alternateAllele"]
								}
								// positionVCF differs from start for indels; needed to build a
								// chr:pos:ref:alt key matching spliceai/gnomad/alphamissense/etc.
								attr.PositionVcf = parseIntOrZero(seqLoc.Attrs["positionVCF"])

								if assembly == "GRCh38" {
									break // Found GRCh38, use it
								}
							}
						}
					}
				}
			}

			// HGVS expressions + per-transcript c./p./consequence
			if hgvsList := allele.Childs["HGVSlist"]; hgvsList != nil && len(hgvsList) > 0 {
				var records []*pbuf.ClinvarHgvsTranscript
				proteinExprs := make(map[string]string)
				for _, hgvs := range hgvsList[0].Childs["HGVS"] {
					var nucAcc, nucExpr string
					var maneSelect, manePlus bool
					if nucleotide := hgvs.Childs["NucleotideExpression"]; nucleotide != nil && len(nucleotide) > 0 {
						nucAcc = nucleotide[0].Attrs["sequenceAccessionVersion"]
						if nucAcc == "" {
							nucAcc = nucleotide[0].Attrs["sequenceAccession"]
						}
						maneSelect = strings.EqualFold(nucleotide[0].Attrs["MANESelect"], "true")
						manePlus = strings.EqualFold(nucleotide[0].Attrs["MANEPlusClinical"], "true")
						if expression := nucleotide[0].Childs["Expression"]; expression != nil && len(expression) > 0 {
							nucExpr = expression[0].InnerText
							attr.HgvsExpressions = append(attr.HgvsExpressions, nucExpr)
						}
					}
					var protExpr string
					if protein := hgvs.Childs["ProteinExpression"]; protein != nil && len(protein) > 0 {
						if expression := protein[0].Childs["Expression"]; expression != nil && len(expression) > 0 {
							protExpr = expression[0].InnerText
						}
						pAcc := protein[0].Attrs["sequenceAccessionVersion"]
						if pAcc == "" {
							pAcc = protein[0].Attrs["sequenceAccession"]
						}
						if pAcc != "" {
							proteinExprs[stripRefSeqVersion(pAcc)] = protExpr
						}
					}
					if !strings.HasPrefix(nucAcc, "NM_") && !strings.HasPrefix(nucAcc, "NR_") &&
						!strings.HasPrefix(nucAcc, "XM_") && !strings.HasPrefix(nucAcc, "XR_") && !strings.HasPrefix(nucAcc, "LRG_") {
						continue
					}
					rec := &pbuf.ClinvarHgvsTranscript{
						Transcript:       nucAcc,
						HgvsC:            nucExpr,
						HgvsP:            protExpr,
						ManeSelect:       maneSelect,
						ManePlusClinical: manePlus,
					}
					if cons := hgvs.Childs["MolecularConsequence"]; cons != nil && len(cons) > 0 {
						rec.SoId = cons[0].Attrs["ID"]
						rec.Consequence = cons[0].Attrs["Type"]
					}
					records = append(records, rec)
				}

				// ClinVar sometimes emits the protein expression in a separate HGVS
				// block (NM_002111.6 in one, NP_002102.4 in another). Pair those via
				// the transcript's RefSeq protein accession.
				var refseqID uint32
				if idStr, ok := config.Dataconf["refseq"]["id"]; ok {
					if v, err := strconv.Atoi(idStr); err == nil {
						refseqID = uint32(v)
					}
				}
				seen := make(map[string]bool)
				for _, rec := range records {
					if rec.HgvsP == "" && refseqID != 0 {
						if pAcc := c.proteinAccessionFor(rec.Transcript, refseqID); pAcc != "" {
							if p, ok := proteinExprs[stripRefSeqVersion(pAcc)]; ok {
								rec.HgvsP = p
							}
						}
					}
					key := rec.Transcript + "|" + rec.HgvsC + "|" + rec.Consequence
					if !seen[key] {
						seen[key] = true
						attr.HgvsTranscripts = append(attr.HgvsTranscripts, rec)
					}
				}
			}

			// Functional consequences
			if fcList := allele.Childs["FunctionalConsequence"]; fcList != nil {
				for _, fc := range fcList {
					consequence := &pbuf.FunctionalConsequence{}
					consequence.SoId = fc.Attrs["Value"]

					if xrefs := fc.Childs["XRef"]; xrefs != nil {
						for _, xref := range xrefs {
							if xref.Attrs["DB"] == "Sequence Ontology" {
								consequence.SoId = xref.Attrs["ID"]
								break
							}
						}
					}

					// Get human-readable name from child elements
					for _, child := range fc.Childs {
						for _, elem := range child {
							if elem.InnerText != "" {
								consequence.Consequence = elem.InnerText
								break
							}
						}
					}

					attr.FunctionalConsequences = append(attr.FunctionalConsequences, consequence)
				}
			}
		}

		// Clinical classifications
		if classifications := classified.Childs["Classifications"]; classifications != nil && len(classifications) > 0 {
			if germline := classifications[0].Childs["GermlineClassification"]; germline != nil && len(germline) > 0 {
				if reviewStatus := germline[0].Childs["ReviewStatus"]; reviewStatus != nil && len(reviewStatus) > 0 {
					attr.ReviewStatus = reviewStatus[0].InnerText
				}
				if description := germline[0].Childs["Description"]; description != nil && len(description) > 0 {
					attr.GermlineClassification = description[0].InnerText
				}
				if dateEval := germline[0].Attrs["DateLastEvaluated"]; dateEval != "" {
					attr.LastEvaluated = dateEval
				}
			}
		}

		// ClinicalAssertions (submissions)
		if assertions := classified.Childs["ClinicalAssertionList"]; assertions != nil && len(assertions) > 0 {
			for _, assertion := range assertions[0].Childs["ClinicalAssertion"] {
				submission := &pbuf.ClinicalSubmission{}
				submission.ScvId = assertion.Attrs["ID"]

				if accession := assertion.Childs["ClinVarAccession"]; accession != nil && len(accession) > 0 {
					submission.SubmitterName = accession[0].Attrs["SubmitterName"]
				}

				if classification := assertion.Childs["Classification"]; classification != nil && len(classification) > 0 {
					submission.DateLastEvaluated = classification[0].Attrs["DateLastEvaluated"]

					if reviewStatus := classification[0].Childs["ReviewStatus"]; reviewStatus != nil && len(reviewStatus) > 0 {
						submission.ReviewStatus = reviewStatus[0].InnerText
					}
					if germClass := classification[0].Childs["GermlineClassification"]; germClass != nil && len(germClass) > 0 {
						submission.Classification = germClass[0].InnerText
					}
				}

				if observed := assertion.Childs["ObservedInList"]; observed != nil && len(observed) > 0 {
					for _, observedIn := range observed[0].Childs["ObservedIn"] {
						// Sample context: germline vs somatic vs de novo, carrier vs
						// affected. Only the method was stored before.
						if sample := observedIn.Childs["Sample"]; sample != nil && len(sample) > 0 {
							if origin := sample[0].Childs["Origin"]; origin != nil && len(origin) > 0 {
								submission.Origin = strings.TrimSpace(origin[0].InnerText)
							}
							if affected := sample[0].Childs["AffectedStatus"]; affected != nil && len(affected) > 0 {
								submission.AffectedStatus = strings.TrimSpace(affected[0].InnerText)
							}
						}
						if method := observedIn.Childs["Method"]; method != nil && len(method) > 0 {
							if methodType := method[0].Childs["MethodType"]; methodType != nil && len(methodType) > 0 {
								submission.MethodType = methodType[0].InnerText
							}
						}
						// Citations attached to this submission (which lab cited what).
						submission.Pmids = append(submission.Pmids, citationPMIDs(observedIn)...)
					}
				}
				if classification := assertion.Childs["Classification"]; classification != nil && len(classification) > 0 {
					submission.Pmids = append(submission.Pmids, citationPMIDs(classification[0])...)
				}
				submission.Pmids = uniqueStrings(submission.Pmids)

				attr.Submissions = append(attr.Submissions, submission)
			}
		}
	}

	// number_submitters is derivable from the submission count (the field was
	// advertised but never populated).
	attr.NumberSubmitters = int32(len(attr.Submissions))

	return attr
}

// citationPMIDs returns the PubMed IDs cited directly under an element
// (<Citation><ID Source="PubMed">…), used for per-submission evidence.
func citationPMIDs(el xmlparser.XMLElement) []string {
	var out []string
	for _, citation := range el.Childs["Citation"] {
		for _, id := range citation.Childs["ID"] {
			if strings.EqualFold(strings.TrimSpace(id.Attrs["Source"]), "PubMed") {
				if v := strings.TrimSpace(id.InnerText); v != "" {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// createXrefs creates cross-references from variant to other databases
func (c *clinvarXML) createXrefs(variation *xmlparser.XMLElement, variationID, sourceID string, attr *pbuf.ClinvarAttr) {

	// Track added xrefs to avoid duplicates
	addedXrefs := make(map[string]bool)

	// Helper function to add xref only if not already added
	addXrefOnce := func(fromID, fromDataset, toID, toDataset string, isTextLink bool) {
		key := fromDataset + ":" + toID + ":" + toDataset
		if !addedXrefs[key] {
			c.d.addXref(fromID, fromDataset, toID, toDataset, isTextLink)
			addedXrefs[key] = true
		}
	}

	// Gene cross-references (using HGNC ID)
	if attr.HgncId != "" && attr.HgncId != "-" {
		addXrefOnce(variationID, sourceID, attr.HgncId, "hgnc", false)
	}

	// Gene Entrez ID
	if attr.GeneId != "" && attr.GeneId != "-" {
		addXrefOnce(variationID, sourceID, attr.GeneId, "entrez", false)
	}

	// Text search links for gene symbol
	// Note: variant name (HGVS expression) not indexed - users search by gene symbol, not HGVS
	// if attr.Name != "" {
	// 	addXrefOnce(attr.Name, textLinkID, variationID, c.source, true)
	// }
	if attr.GeneSymbol != "" {
		addXrefOnce(attr.GeneSymbol, textLinkID, variationID, c.source, true)

		// Gene symbol → human gene databases cross-reference
		// addHumanGeneXrefsAll creates xrefs to HGNC, Entrez, and Ensembl
		// Search "BRCA1" returns gene entries, then "BRCA1 >> clinvar" returns all variants
		c.d.addHumanGeneXrefsAll(attr.GeneSymbol, variationID, sourceID)
	}

	// NOTE: Clinical significance removed from text search
	// Searching "Pathogenic" returns thousands of random variants - not useful
	// Better workflow: gene >> clinvar or disease >> clinvar, then filter by attribute
	// if attr.GermlineClassification != "" {
	// 	addXrefOnce(attr.GermlineClassification, textLinkID, variationID, c.source, true)
	// }

	// Get ClassifiedRecord for XRefs
	if classifiedRecords := variation.Childs["ClassifiedRecord"]; classifiedRecords != nil && len(classifiedRecords) > 0 {
		classified := classifiedRecords[0]

		// PRIORITY: extract the aggregate germline condition — the single defining
		// condition the germline classification is FOR. ClinVar flags it with
		// ContributesToAggregateClassification="true" and marks its Preferred name.
		// We expose it as an explicit attr and emit its condition xref FIRST so
		// >>clinvar>>mondo leads with the defining condition (not an alphabetically
		// sorted neighbour like "Becker" ahead of "Duchenne").
		c.extractAggregateCondition(classified, variationID, sourceID, attr, addXrefOnce)

		// SimpleAllele XRefs
		if simpleAlleles := classified.Childs["SimpleAllele"]; simpleAlleles != nil && len(simpleAlleles) > 0 {
			allele := simpleAlleles[0]

			if xrefLists := allele.Childs["XRefList"]; xrefLists != nil && len(xrefLists) > 0 {
				for _, xref := range xrefLists[0].Childs["XRef"] {
					db := strings.ToLower(xref.Attrs["DB"])
					id := xref.Attrs["ID"]

					// Map database names to biobtree dataset names and create xrefs
					switch db {
					case "dbsnp":
						attr.DbsnpId = "rs" + id // Store dbSNP ID with "rs" prefix in attributes
						if _, exists := config.Dataconf["dbsnp"]; exists {
							addXrefOnce(variationID, sourceID, "rs"+id, "dbsnp", false)
						}
					case "omim":
						if _, exists := config.Dataconf["omim"]; exists {
							addXrefOnce(variationID, sourceID, id, "omim", false)
						}
					case "medgen":
						if _, exists := config.Dataconf["medgen"]; exists {
							addXrefOnce(variationID, sourceID, id, "medgen", false)
						}
					case "mondo":
						if _, exists := config.Dataconf["mondo"]; exists {
							addXrefOnce(variationID, sourceID, id, "mondo", false)
						}
					case "orphanet":
						if _, exists := config.Dataconf["orphanet"]; exists {
							addXrefOnce(variationID, sourceID, id, "orphanet", false)
						}
					}
				}
			}
		}

		// Condition/Phenotype cross-references from RCVList. Each RCV is also a
		// per-condition classification: ClinVar can attach different classes to
		// different conditions of the same VCV (the aggregate fields only keep the
		// preferred one), so collect them for multi-RCV records below.
		var rcvRows []*pbuf.RcvClassification
		if rcvList := classified.Childs["RCVList"]; rcvList != nil && len(rcvList) > 0 {
			for _, rcvAccession := range rcvList[0].Childs["RCVAccession"] {
				rcvRow := &pbuf.RcvClassification{RcvAccession: strings.TrimSpace(rcvAccession.Attrs["Accession"])}
				if v, verr := strconv.Atoi(strings.TrimSpace(rcvAccession.Attrs["Version"])); verr == nil {
					rcvRow.RcvVersion = int32(v)
				}
				if conditionList := rcvAccession.Childs["ClassifiedConditionList"]; conditionList != nil && len(conditionList) > 0 {
					for _, condition := range conditionList[0].Childs["ClassifiedCondition"] {
						conditionDB := condition.Attrs["DB"]
						conditionID := condition.Attrs["ID"]
						conditionName := condition.InnerText
						// First condition describes the RCV; the rest are additional
						// traits of the same RCV (still emitted as xrefs/phenotypes).
						if rcvRow.ConditionName == "" && conditionName != "" {
							rcvRow.ConditionName = conditionName
							rcvRow.ConditionDb = conditionDB
							rcvRow.ConditionId = conditionID
						}

						// Store phenotype info
						if conditionName != "" {
							attr.PhenotypeList = append(attr.PhenotypeList, conditionName)
						}
						if conditionID != "" {
							attr.PhenotypeIds = append(attr.PhenotypeIds, conditionID)
						}

						// Create cross-reference to MedGen/MONDO/HPO
						datasetName := strings.ToLower(conditionDB)
						if conditionID != "" {
							// Map database names
							switch datasetName {
							case "medgen":
								if _, exists := config.Dataconf["medgen"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "medgen", false)
								}
							case "mondo":
								if _, exists := config.Dataconf["mondo"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "mondo", false)
								}
							case "human phenotype ontology", "hpo":
								if _, exists := config.Dataconf["hpo"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "hpo", false)
								}
							case "omim":
								if _, exists := config.Dataconf["omim"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "omim", false)
								}
							case "orphanet":
								if _, exists := config.Dataconf["orphanet"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "orphanet", false)
								}
							case "mesh":
								if _, exists := config.Dataconf["mesh"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "mesh", false)
								}
							case "efo":
								if _, exists := config.Dataconf["efo"]; exists {
									addXrefOnce(variationID, sourceID, conditionID, "efo", false)
								}
							}
						}
					}
				}

				// RCV-level classification (Description carries the class text plus
				// DateLastEvaluated/SubmissionCount; ReviewStatus is its own element).
				if rcvClass := rcvAccession.Childs["RCVClassifications"]; rcvClass != nil && len(rcvClass) > 0 {
					if germ := rcvClass[0].Childs["GermlineClassification"]; germ != nil && len(germ) > 0 {
						if rs := germ[0].Childs["ReviewStatus"]; rs != nil && len(rs) > 0 {
							rcvRow.ReviewStatus = strings.TrimSpace(rs[0].InnerText)
						}
						if desc := germ[0].Childs["Description"]; desc != nil && len(desc) > 0 {
							rcvRow.Classification = strings.TrimSpace(desc[0].InnerText)
							rcvRow.DateLastEvaluated = strings.TrimSpace(desc[0].Attrs["DateLastEvaluated"])
							if n, nerr := strconv.Atoi(strings.TrimSpace(desc[0].Attrs["SubmissionCount"])); nerr == nil {
								rcvRow.SubmissionCount = int32(n)
							}
						}
					}
				}
				if rcvRow.RcvAccession != "" {
					rcvRows = append(rcvRows, rcvRow)
				}
			}
		}
		// Single-RCV records are exactly the aggregate already stored above; the
		// per-condition split only adds information when the VCV has several.
		if len(rcvRows) > 1 {
			attr.Rcv = rcvRows
		}

		// Additional condition cross-references from Classifications/GermlineClassification/ConditionList
		// This is where MONDO and other comprehensive XRefs are located
		if classifications := classified.Childs["Classifications"]; classifications != nil && len(classifications) > 0 {
			for _, classification := range classifications {
				if germlineList := classification.Childs["GermlineClassification"]; germlineList != nil && len(germlineList) > 0 {
					for _, germline := range germlineList {
						if conditionList := germline.Childs["ConditionList"]; conditionList != nil && len(conditionList) > 0 {
							for _, traitSet := range conditionList[0].Childs["TraitSet"] {
								if traits := traitSet.Childs["Trait"]; traits != nil {
									for _, trait := range traits {
										// Get trait name for phenotype list
										if names := trait.Childs["Name"]; names != nil && len(names) > 0 {
											for _, name := range names {
												if elements := name.Childs["ElementValue"]; elements != nil && len(elements) > 0 {
													traitName := elements[0].InnerText
													if traitName != "" {
														attr.PhenotypeList = append(attr.PhenotypeList, traitName)
													}
												}
											}
										}

										// Parse XRefs from Trait (this has MONDO, MedGen, OMIM, etc.)
										if xrefs := trait.Childs["XRef"]; xrefs != nil {
											for _, xref := range xrefs {
												db := strings.ToLower(xref.Attrs["DB"])
												id := xref.Attrs["ID"]

												if id != "" {
													// Store in phenotype_ids
													attr.PhenotypeIds = append(attr.PhenotypeIds, id)

													// Create cross-references
													switch db {
													case "medgen":
														if _, exists := config.Dataconf["medgen"]; exists {
															addXrefOnce(variationID, sourceID, id, "medgen", false)
														}
													case "mondo":
														if _, exists := config.Dataconf["mondo"]; exists {
															addXrefOnce(variationID, sourceID, id, "mondo", false)
														}
													case "omim":
														if _, exists := config.Dataconf["omim"]; exists {
															addXrefOnce(variationID, sourceID, id, "omim", false)
														}
													case "orphanet":
														if _, exists := config.Dataconf["orphanet"]; exists {
															addXrefOnce(variationID, sourceID, id, "orphanet", false)
														}
													case "human phenotype ontology", "hpo":
														if _, exists := config.Dataconf["hpo"]; exists {
															addXrefOnce(variationID, sourceID, id, "hpo", false)
														}
													case "mesh":
														if _, exists := config.Dataconf["mesh"]; exists {
															addXrefOnce(variationID, sourceID, id, "mesh", false)
														}
													case "efo":
														if _, exists := config.Dataconf["efo"]; exists {
															addXrefOnce(variationID, sourceID, id, "efo", false)
														}
													}
												}
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}

		// PubMed citations from Classifications/GermlineClassification
		if classifications := classified.Childs["Classifications"]; classifications != nil && len(classifications) > 0 {
			for _, classification := range classifications {
				if germlineList := classification.Childs["GermlineClassification"]; germlineList != nil && len(germlineList) > 0 {
					for _, germline := range germlineList {
						// Extract citations
						if citations := germline.Childs["Citation"]; citations != nil {
							for _, citation := range citations {
								if ids := citation.Childs["ID"]; ids != nil {
									for _, id := range ids {
										if id.Attrs["Source"] == "PubMed" && id.InnerText != "" {
											if _, exists := config.Dataconf["pubmed"]; exists {
												addXrefOnce(variationID, sourceID, id.InnerText, "pubmed", false)
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}

		// PubMed citations from ClinicalAssertions (individual submissions)
		if assertions := classified.Childs["ClinicalAssertionList"]; assertions != nil && len(assertions) > 0 {
			for _, assertion := range assertions[0].Childs["ClinicalAssertion"] {
				// Check in ObservedInList
				if observedList := assertion.Childs["ObservedInList"]; observedList != nil && len(observedList) > 0 {
					for _, observedIn := range observedList[0].Childs["ObservedIn"] {
						if citations := observedIn.Childs["Citation"]; citations != nil {
							for _, citation := range citations {
								if ids := citation.Childs["ID"]; ids != nil {
									for _, id := range ids {
										if id.Attrs["Source"] == "PubMed" && id.InnerText != "" {
											if _, exists := config.Dataconf["pubmed"]; exists {
												addXrefOnce(variationID, sourceID, id.InnerText, "pubmed", false)
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}

	// Remove duplicates from arrays.
	// Phenotypes use order-preserving dedup so the aggregate/defining condition
	// (prepended by extractAggregateCondition) stays first — do NOT alphabetize
	// them, which is what surfaced the wrong condition ahead of the defining one.
	attr.PhenotypeList = uniqueStringsStable(attr.PhenotypeList)
	attr.PhenotypeIds = uniqueStringsStable(attr.PhenotypeIds)
	attr.HgvsExpressions = uniqueStrings(attr.HgvsExpressions)
	attr.OtherNames = uniqueStrings(attr.OtherNames)
}

// extractAggregateCondition finds the aggregate germline condition — the single
// defining condition the germline classification is rendered FOR — and exposes it
// as attr.GermlineCondition/GermlineConditionId, prepends it to the phenotype
// arrays, and emits its condition xref first. In ClinVar VCV 2.x the aggregate
// TraitSet is flagged ContributesToAggregateClassification="true" and its Trait
// carries a Name with ElementValue Type="Preferred". The first such TraitSet with a
// real (non-placeholder) preferred trait wins.
func (c *clinvarXML) extractAggregateCondition(classified xmlparser.XMLElement, variationID, sourceID string, attr *pbuf.ClinvarAttr, addXrefOnce func(fromID, fromDataset, toID, toDataset string, isTextLink bool)) {
	if attr.GermlineCondition != "" {
		return
	}
	classifications := classified.Childs["Classifications"]
	if len(classifications) == 0 {
		return
	}
	for _, classification := range classifications {
		for _, germline := range classification.Childs["GermlineClassification"] {
			condLists := germline.Childs["ConditionList"]
			if len(condLists) == 0 {
				continue
			}
			for _, traitSet := range condLists[0].Childs["TraitSet"] {
				if traitSet.Attrs["ContributesToAggregateClassification"] != "true" {
					continue
				}
				for _, trait := range traitSet.Childs["Trait"] {
					name := preferredTraitName(trait)
					if name == "" || isPlaceholderCondition(name) {
						continue
					}
					condID, condDB := bestTraitXref(trait)

					attr.GermlineCondition = name
					attr.GermlineConditionId = condID

					// Prepend to phenotype arrays so the defining condition leads.
					attr.PhenotypeList = append([]string{name}, attr.PhenotypeList...)
					if condID != "" {
						attr.PhenotypeIds = append([]string{condID}, attr.PhenotypeIds...)
					}

					// Emit the defining condition's xref first (deduped against later paths).
					if condID != "" && condDB != "" {
						if _, exists := config.Dataconf[condDB]; exists {
							addXrefOnce(variationID, sourceID, condID, condDB, false)
						}
					}
					return // first real aggregate condition wins
				}
			}
		}
	}
}

// preferredTraitName returns the Trait's Name whose ElementValue Type="Preferred";
// falls back to the first non-empty name if no Preferred is present.
func preferredTraitName(trait xmlparser.XMLElement) string {
	var fallback string
	for _, name := range trait.Childs["Name"] {
		for _, elem := range name.Childs["ElementValue"] {
			if elem.InnerText == "" {
				continue
			}
			if elem.Attrs["Type"] == "Preferred" {
				return elem.InnerText
			}
			if fallback == "" {
				fallback = elem.InnerText
			}
		}
	}
	return fallback
}

// bestTraitXref returns the Trait's best condition xref (id, dataset), preferring
// MONDO, then OMIM, MedGen, Orphanet, HPO. Returns "","" if none present.
func bestTraitXref(trait xmlparser.XMLElement) (string, string) {
	rank := map[string]int{"mondo": 1, "omim": 2, "medgen": 3, "orphanet": 4, "hpo": 5}
	bestID, bestDB, bestRank := "", "", 99
	for _, xref := range trait.Childs["XRef"] {
		db := strings.ToLower(xref.Attrs["DB"])
		if db == "human phenotype ontology" {
			db = "hpo"
		}
		id := xref.Attrs["ID"]
		if id == "" {
			continue
		}
		if r, ok := rank[db]; ok && r < bestRank {
			bestRank, bestID, bestDB = r, id, db
		}
	}
	return bestID, bestDB
}

// isPlaceholderCondition reports whether a ClinVar condition name is a non-specific
// placeholder that should not be treated as the defining aggregate condition.
func isPlaceholderCondition(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "not specified", "not provided", "see cases", "":
		return true
	}
	return false
}

// uniqueStringsStable removes duplicates while preserving first-seen order.
func uniqueStringsStable(input []string) []string {
	if len(input) == 0 {
		return input
	}
	seen := make(map[string]bool, len(input))
	result := make([]string, 0, len(input))
	for _, item := range input {
		if item != "" && !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}
	return result
}

// uniqueStrings removes duplicates from string slice
func uniqueStrings(input []string) []string {
	if len(input) == 0 {
		return input
	}

	seen := make(map[string]bool)
	result := []string{}

	for _, item := range input {
		if item != "" && !seen[item] {
			seen[item] = true
			result = append(result, item)
		}
	}

	sort.Strings(result)
	return result
}
