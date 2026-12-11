package update

import (
	"biobtree/configs"
	"biobtree/pbuf"
	"biobtree/service"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"biobtree/util"

	"github.com/vbauerster/mpb"
)

const textLinkID = "0"
const textStoreID = "-1"
const tab = "\t"
const newline = "\n"

// pageKeySep separates the root key from the dataset+page suffix in page keys.
// Page key format: rootKey + \x00 + datasetKey(2 chars) + pageIndex(variable)
// Example: "TOXIN\x00AAC" where "AA" is dataset, "C" is page index
// MUST match the format used in generate/mergeg.go during database creation.
const pageKeySep = "\x00"

// LMDBMaxKeySize is the maximum key size for LMDB (default 511 bytes)
// Keys longer than this will be skipped to prevent MDB_BAD_VALSIZE errors
const LMDBMaxKeySize = 511

var fileBufSize = 65536
var chunkIdx = "df"

var mutex = &sync.Mutex{}
var config *configs.Conf

// InitConfig initializes the package-level config for source checking
// Call this before using CheckSourceChanged outside of a DataUpdate context
func InitConfig(c *configs.Conf) {
	config = c
}

var allEnsembls = []string{"ensembl", "ensembl_fungi", "ensembl_bacteria", "ensembl_metazoa", "ensembl_plants", "ensembl_protists"}

type DataUpdate struct {
	totalParsedEntry       uint64
	wg                     *sync.WaitGroup
	inDatasets             map[string]bool
	datasets2              []string // after resolving the input datasets
	start                  time.Time
	mergeGateCh            *chan mergeInfo // Channel for sending files to merge pipeline
	invalidXrefs           util.HashMaper
	sampleXrefs            util.HashMaper
	ontologyNameCache      sync.Map // "datasetID:id" -> map[string]bool of lowercased name+synonyms (exact-match verification)
	sampleCount            int
	sampleWritten          bool
	uniprotFtp             string
	uniprotFtpPath         string
	ebiFtp                 string
	ebiFtpPath             string
	uniprotEntryCounts     map[string]uint64
	p                      *mpb.Progress
	targetDatasets         map[string]bool
	hasTargets             bool
	selectedGenomes        []string
	selectedGenomesPattern []string
	selectedTaxids         []int
	orthologsIDs           map[int]bool
	orthologsActive        bool
	orthologsAllActive     bool
	skipEnsembl            bool
	progChan               chan *progressInfo
	progWg                 sync.WaitGroup  // waits for showProgres to drain before stats are applied
	parsedMu               sync.Mutex      // guards parsedDatasets (parsers and showProgres write it)
	parsedDatasets         map[string]bool // datasets whose parser completed in this run
	progInterval           int64
	lookupService          *service.Service  // Service for database lookups
	bucketPool             *HybridWriterPool // Bucket writer pool for optimized datasets
	bucketWg               *sync.WaitGroup   // WaitGroup for bucket writers
	useLookupDB            bool              // Flag to enable/disable lookup database loading
	resumeSort             bool              // Flag to resume from sorting phase (skip data processing)
	forceRebuild           bool              // Flag to force reprocessing even if source unchanged
	datasetState           *DatasetState     // State tracking for incremental updates
	// Gene xref lookup statistics (for summary logging)
	geneXrefStats *geneXrefStats
}

// geneXrefStats tracks success/failure counts for gene symbol lookups
type geneXrefStats struct {
	sync.Mutex
	hgncFound       int64
	hgncNotFound    int64
	entrezFound     int64
	entrezNotFound  int64
	entrezNotHuman  int64 // found in Entrez but failed isHumanGene check
	ensemblFound    int64
	ensemblNotFound int64
	lastLogCount    int64 // total lookups at last log
}

type progressInfo struct {
	dataset         string
	currentKBPerSec int64
	done            bool
	waiting         bool
	mergeOnly       bool // true if dataset was already processed and only needs merge
}

func NewDataUpdate(datasets map[string]bool, targetDatasets, ensemblSpecies, ensemblSpeciesPattern []string, genometaxids []int, skipEnsembl bool, orthologIDs map[int]bool, orthologs, orthologsAll bool, conf *configs.Conf, chkIdx string, useLookupDB bool) *DataUpdate {

	chunkIdx = chkIdx
	config = conf

	targetDatasetMap := map[string]bool{}

	if len(targetDatasets) > 0 {

		for _, dt := range targetDatasets {
			if _, ok := config.Dataconf[dt]; ok {
				targetDatasetMap[dt] = true
				//now aliases if exist
				if _, ok := config.Dataconf[dt]["aliases"]; ok {
					aliases := strings.Split(config.Dataconf[dt]["aliases"], ",")
					for _, ali := range aliases {
						targetDatasetMap[ali] = true
					}
				}

			}

		}
	}

	loc := config.Appconf["uniprot_ftp"]
	uniprotftpAddr := config.Appconf["uniprot_ftp_"+loc]
	uniprotftpPath := config.Appconf["uniprot_ftp_"+loc+"_path"]

	ebiftp := config.Appconf["ebi_ftp"]
	ebiftppath := config.Appconf["ebi_ftp_path"]

	// chunk buffer size
	var progInterval = 3
	if _, ok := config.Appconf["progressInterval"]; ok {
		var err error
		progInterval, err = strconv.Atoi(config.Appconf["progressInterval"])
		if err != nil {
			panic("Invalid progressInterval definition")
		}
	}

	if orthologsAll {
		orthologs = true
	}

	return &DataUpdate{
		invalidXrefs:           util.NewHashMap(300),
		sampleXrefs:            util.NewHashMap(400),
		uniprotFtp:             uniprotftpAddr,
		uniprotFtpPath:         uniprotftpPath,
		ebiFtp:                 ebiftp,
		ebiFtpPath:             ebiftppath,
		targetDatasets:         targetDatasetMap,
		hasTargets:             len(targetDatasetMap) > 0,
		selectedGenomes:        ensemblSpecies,
		selectedGenomesPattern: ensemblSpeciesPattern,
		selectedTaxids:         genometaxids,
		progInterval:           int64(progInterval),
		progChan:               make(chan *progressInfo, 1000),
		parsedDatasets:         make(map[string]bool),
		start:                  time.Now(),
		inDatasets:             datasets,
		orthologsIDs:           orthologIDs,
		orthologsActive:        orthologs,
		orthologsAllActive:     orthologsAll,
		skipEnsembl:            skipEnsembl,
		useLookupDB:            useLookupDB,
		geneXrefStats:          &geneXrefStats{},
	}

}

// SetResumeSort enables resume-from-sort mode (skips data processing, only does sort+concat+meta)
func (d *DataUpdate) SetResumeSort(resume bool) {
	d.resumeSort = resume
}

// SetForceRebuild enables force mode (reprocess datasets even if source unchanged)
func (d *DataUpdate) SetForceRebuild(force bool) {
	d.forceRebuild = force
}

func (d *DataUpdate) Update() (uint64, uint64) {

	log.Println("Update running please wait...")

	// Initialize lookup database for keyword-based xref resolution
	d.initLookupDB()
	defer func() {
		d.LogGeneXrefStatsFinal()
		d.closeLookupDB()
	}()

	// first check update for ensembl meta
	checkEnsemblUpdate(d)

	// select ensembls
	ensembls := d.selectEnsembls()

	for _, ens := range allEnsembls { // remove from here because ensembl handled differently after selection
		if _, ok := d.inDatasets[ens]; ok {
			delete(d.inDatasets, ens)
		}
	}

	// Resume mode doesn't need datasets - it works with existing bucket files
	if len(ensembls) <= 0 && len(d.inDatasets) <= 0 && !d.resumeSort {
		log.Println("No genome found for indexing")
		return 0, 0
	}

	var wg sync.WaitGroup
	var mergeGateCh = make(chan mergeInfo, 10000)

	d.wg = &wg
	d.mergeGateCh = &mergeGateCh

	// Initialize bucket system for optimized datasets
	LoadBucketSystemConfig()
	bucketConfigs := LoadBucketConfigs()

	// Auto-create bucket configs for derived datasets (datasets from xref*.json without explicit bucketMethod)
	// This enables source-tagged directories for all datasets
	bucketConfigs = LoadDerivedBucketConfigs(bucketConfigs)

	var bucketWg sync.WaitGroup
	d.bucketWg = &bucketWg
	// Use outDir (not indexDir) because bucket writer now handles federation paths internally:
	// {outDir}/{federation}/index/{dataset}/{subdir}/bucket_*.txt
	d.bucketPool = NewHybridWriterPoolWithFederation(bucketConfigs, config.Appconf["outDir"], &bucketWg, config.DatasetNameFederation)
	if len(bucketConfigs) > 0 {
		log.Printf("Bucket system initialized with %d configured datasets, federation support enabled", len(bucketConfigs))
	}

	// Load dataset state for incremental updates (from main output directory)
	d.datasetState, _ = LoadDatasetState(config.Appconf["outDir"])
	d.datasetState.BuildVersion = "1.8.0" // TODO: use actual version

	// Clean up any datasets that were interrupted in a previous build
	// These have status "processing" and their bucket files may be corrupted/incomplete
	// Uses federated cleanup to handle files across all federations
	if err := CleanupInterruptedDatasets(d.datasetState, config.Appconf["indexDir"], config.Appconf["outDir"], config.Dataconf, config.DatasetNameFederation); err != nil {
		log.Printf("Warning: failed to cleanup interrupted datasets: %v", err)
	}

	// Resume mode: skip data processing, go directly to sort+concat+meta
	if d.resumeSort {
		log.Println("Resume mode: skipping data processing, starting from sort phase")

		// Mark existing bucket files as created
		fileCount := d.bucketPool.MarkExistingFilesCreated()
		if fileCount == 0 {
			log.Println("Warning: No existing bucket files found to resume")
			return 0, 0
		}

		// Sort all bucket files
		log.Println("Sorting bucket files...")
		concatStart := time.Now()
		sortDurations, sortErr := SortAllBuckets(d.bucketPool, 0)
		if sortErr != nil {
			log.Printf("Error sorting buckets: %v", sortErr)
		}

		// Concatenate buckets and move to index directory (federated)
		log.Println("Concatenating bucket files across federations...")
		bucketStats, err := ConcatenateBucketsFederated(d.bucketPool, config.Appconf["outDir"], chunkIdx, d.datasetState)
		concatDuration := time.Since(concatStart)
		if err != nil {
			log.Printf("Error concatenating buckets: %v", err)
			return 0, 0
		}

		var bucketLines uint64
		if bucketStats != nil {
			bucketLines = bucketStats.TotalLines
			for datasetName, lineCount := range bucketStats.PerDataset {
				d.addKVStat(datasetName, lineCount)
			}
			// Resume path: every bucket file belongs to a dataset that was parsed
			// in the interrupted run, so replace all stats.
			d.applyEdgeStats(concatDuration, mergeDurations(sortDurations, bucketStats.PerDatasetDuration), false)
		}
		log.Printf("Bucket processing complete (%d lines after deduplication)", bucketLines)

		// Save dataset state (per-dataset kv_size is set during bucket processing)
		if d.datasetState != nil {
			if err := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); err != nil {
				log.Printf("Warning: failed to save dataset state: %v", err)
			}
		}

		log.Println("Resume complete.")
		return 0, bucketLines
	}

	var wgBmerge sync.WaitGroup
	binarymerge := mergeb{
		wg:          &wgBmerge,
		mergeGateCh: &mergeGateCh,
	}
	wgBmerge.Add(1)
	go binarymerge.start()

	// first start ensembls
	if len(ensembls) > 0 && !d.skipEnsembl {
		// Cleanup ensembl datasets BEFORE processing starts
		// Ensembl is handled separately from other datasets (removed from inDatasets),
		// so it needs its own cleanup phase here
		for ens := range ensembls {
			// Check if dataset should be skipped (already built and source unchanged)
			if !d.forceRebuild && d.shouldSkipDataset(ens) {
				log.Printf("Skipping ensembl dataset %s (already built and source unchanged)", ens)
				delete(ensembls, ens)
				continue
			}

			// Mark dataset as "processing" for crash recovery
			if d.datasetState != nil {
				d.datasetState.MarkDatasetProcessing(ens)
				// Set federation from config (defaults to "main" if not specified)
				if federation, ok := config.DatasetNameFederation[ens]; ok && federation != "" {
					d.datasetState.SetFederation(ens, federation)
				} else {
					d.datasetState.SetFederation(ens, "main")
				}
			}

			// Clean up old bucket files and sorted files before re-processing
			if err := CleanupForIncrementalUpdateFederated(ens, config.Appconf["outDir"], config.DatasetNameFederation, config.Dataconf); err != nil {
				log.Printf("Warning: cleanup failed for ensembl dataset %s: %v", ens, err)
			}
		}

		// Save state after cleanup (crash recovery)
		if d.datasetState != nil && len(ensembls) > 0 {
			if err := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); err != nil {
				log.Printf("Warning: failed to save processing state for ensembl: %v", err)
			}
		}

		for ens := range ensembls {
			d.datasets2 = append(d.datasets2, ens) // for the progress bar
			d.progChan <- &progressInfo{dataset: ens, waiting: true}
			d.wg.Add(1)
		}
		go d.updateEnsembls(ensembls)
	}

	// ============================================================================
	// PHASE 1: Cleanup all datasets BEFORE any processing starts
	// ============================================================================
	// This prevents race conditions where one dataset's cleanup could delete
	// files that another dataset's goroutine is actively writing.
	// Previously, cleanup and goroutine spawning were interleaved in a single loop,
	// causing files to be deleted while other datasets were still processing.
	// ============================================================================

	// Collect datasets that need processing (not skipped, not merge-only)
	var datasetsToProcess []string

	for data := range d.inDatasets {
		// Check if dataset should be skipped (already built and source unchanged)
		if d.shouldSkipDataset(data) {
			log.Printf("Skipping dataset %s (already built and source unchanged)", data)
			continue
		}

		// Check if dataset needs "merge only" (was processed but not merged)
		// In this case, skip parsing but include in datasets2 for merge
		if d.needsMergeOnly(data) {
			log.Printf("Dataset %s needs merge only (already processed), skipping parsing", data)
			d.datasets2 = append(d.datasets2, data)
			// Signal done immediately since no processing needed
			// Set mergeOnly=true to preserve original build_duration from previous run
			d.progChan <- &progressInfo{dataset: data, done: true, mergeOnly: true}
			continue
		}

		// This dataset needs processing
		datasetsToProcess = append(datasetsToProcess, data)

		// Mark dataset as "processing" BEFORE cleanup/processing starts
		// This ensures if we crash mid-processing, next run will rebuild
		// Skip meta-datasets (ontology, chembl) - they spawn sub-datasets and don't do actual work
		isMetaDataset := data == "ontology" || data == "chembl"
		if d.datasetState != nil && !isMetaDataset {
			d.datasetState.MarkDatasetProcessing(data)
			// Set federation from config (defaults to "main" if not specified)
			if federation, ok := config.DatasetNameFederation[data]; ok && federation != "" {
				d.datasetState.SetFederation(data, federation)
			} else {
				d.datasetState.SetFederation(data, "main")
			}
			// Save immediately so crash recovery works
			if err := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); err != nil {
				log.Printf("Warning: failed to save processing state for %s: %v", data, err)
			}
		}

		// Clean up old bucket files and sorted files before re-processing
		// This ensures incremental updates don't leave stale data
		// Skip meta-datasets - their sub-datasets handle their own cleanup
		// Uses federated cleanup to handle files across all federations
		if !isMetaDataset {
			if err := CleanupForIncrementalUpdateFederated(data, config.Appconf["outDir"], config.DatasetNameFederation, config.Dataconf); err != nil {
				log.Printf("Warning: cleanup failed for %s: %v", data, err)
			}
		}
	}

	log.Printf("Phase 1 complete: cleaned up %d datasets, now starting processing phase", len(datasetsToProcess))

	// ============================================================================
	// PHASE 2: Spawn processing goroutines AFTER all cleanups are complete
	// ============================================================================

	for _, data := range datasetsToProcess {
		switch data {
		case "uniprot":
			d.wg.Add(1)
			u := uniprot{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go u.update(d.selectedTaxids)
			break
		case "taxonomy":
			d.wg.Add(1)
			t := taxonomy{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go t.update()
			break
		case "hgnc":
			d.wg.Add(1)
			h := hgnc{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go h.update()
			break
		case "chebi":
			d.wg.Add(1)
			c := chebi{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go c.update()
			break
		case "interpro":
			d.wg.Add(1)
			i := interpro{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go i.update()
			break
		case "uniparc":
			d.wg.Add(1)
			u := uniparc{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go u.update()
			break
		case "uniref50":
			d.wg.Add(1)
			u := uniref{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go u.update()
			break
		case "uniref90":
			d.wg.Add(1)
			u := uniref{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go u.update()
			break
		case "uniref100":
			d.wg.Add(1)
			u := uniref{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go u.update()
			break
		case "hmdb":
			d.wg.Add(1)
			h := hmdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go h.update()
			break
		case "patent":
			d.wg.Add(1)
			p := patents{source: data, d: d, dataPath: config.Dataconf[data]["path"]}
			d.datasets2 = append(d.datasets2, data)
			go p.update()
			break
		case "clinical_trials":
			d.wg.Add(1)
			ct := clinicalTrials{source: data, d: d, dataPath: config.Dataconf[data]["path"]}
			d.datasets2 = append(d.datasets2, data)
			go ct.update()
			break
		case "string":
			d.wg.Add(1)
			str := stringProcessor{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go str.update(d.selectedTaxids)
			break
		case "reactome":
			d.wg.Add(1)
			r := reactome{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go r.update()
			break
		case "ontology":
			// Process all ontology datasets at once
			ontologyDatasets := []string{"go", "eco", "efo", "uberon", "cl", "mondo", "hpo", "doid", "upheno", "mp", "zp", "xpo", "wbphenotype", "fypo", "oba", "pato", "obi", "xco", "bao"}
			for _, ontoData := range ontologyDatasets {
				// Check if child dataset should be skipped (already built and source unchanged)
				if !d.forceRebuild && d.shouldSkipDataset(ontoData) {
					log.Printf("Skipping dataset %s (already built and source unchanged)", ontoData)
					continue
				}
				// Clean up child dataset before processing (meta-datasets skip cleanup in Phase 1)
				if err := CleanupForIncrementalUpdateFederated(ontoData, config.Appconf["outDir"], config.DatasetNameFederation, config.Dataconf); err != nil {
					log.Printf("Warning: cleanup failed for %s: %v", ontoData, err)
				}
				switch ontoData {
				case "go":
					d.wg.Add(1)
					g := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "GO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go g.update()
				case "efo":
					d.wg.Add(1)
					g := ontology{source: ontoData, d: d, prefixURL: "http://www.ebi.ac.uk/efo/", idPrefix: "EFO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go g.update()
				case "eco":
					d.wg.Add(1)
					g := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "ECO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go g.update()
				case "uberon":
					d.wg.Add(1)
					u := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "UBERON:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go u.update()
				case "cl":
					d.wg.Add(1)
					c := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "CL:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go c.update()
				case "doid":
					d.wg.Add(1)
					dd := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "DOID:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go dd.update()
				case "mp":
					d.wg.Add(1)
					mpo := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "MP:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go mpo.update()
				case "zp":
					d.wg.Add(1)
					zpo := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "ZP:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go zpo.update()
				case "xpo":
					d.wg.Add(1)
					xpo := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "XPO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go xpo.update()
				case "wbphenotype":
					d.wg.Add(1)
					wbp := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "WBPhenotype:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go wbp.update()
				case "fypo":
					d.wg.Add(1)
					fyp := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "FYPO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go fyp.update()
				case "upheno":
					d.wg.Add(1)
					up := ontology{source: ontoData, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "UPHENO:"}
					d.datasets2 = append(d.datasets2, ontoData)
					go up.update()
				case "mondo":
					d.wg.Add(1)
					m := mondo{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go m.update()
				case "hpo":
					d.wg.Add(1)
					h := hpo{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go h.update()
				case "oba":
					d.wg.Add(1)
					ob := oba{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go ob.update()
				case "pato":
					d.wg.Add(1)
					pt := pato{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go pt.update()
				case "obi":
					d.wg.Add(1)
					ob := obi{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go ob.update()
				case "xco":
					d.wg.Add(1)
					xc := xco{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go xc.update()
				case "bao":
					d.wg.Add(1)
					ba := bao{source: ontoData, d: d}
					d.datasets2 = append(d.datasets2, ontoData)
					go ba.update()
				}
			}
			break
		case "go":
			d.wg.Add(1)
			g := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "GO:"}
			d.datasets2 = append(d.datasets2, data)
			go g.update()
			break
		case "efo":
			d.wg.Add(1)
			g := ontology{source: data, d: d, prefixURL: "http://www.ebi.ac.uk/efo/", idPrefix: "EFO:"}
			d.datasets2 = append(d.datasets2, data)
			go g.update()
			break
		case "eco":
			d.wg.Add(1)
			g := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "ECO:"}
			d.datasets2 = append(d.datasets2, data)
			go g.update()
			break
		case "uberon":
			d.wg.Add(1)
			u := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "UBERON:"}
			d.datasets2 = append(d.datasets2, data)
			go u.update()
			break
		case "cl":
			d.wg.Add(1)
			c := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "CL:"}
			d.datasets2 = append(d.datasets2, data)
			go c.update()
			break
		case "doid":
			d.wg.Add(1)
			dd := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "DOID:"}
			d.datasets2 = append(d.datasets2, data)
			go dd.update()
			break
		case "mp":
			d.wg.Add(1)
			mpo := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "MP:"}
			d.datasets2 = append(d.datasets2, data)
			go mpo.update()
			break
		case "zp":
			d.wg.Add(1)
			zpo := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "ZP:"}
			d.datasets2 = append(d.datasets2, data)
			go zpo.update()
			break
		case "xpo":
			d.wg.Add(1)
			xpo := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "XPO:"}
			d.datasets2 = append(d.datasets2, data)
			go xpo.update()
			break
		case "wbphenotype":
			d.wg.Add(1)
			wbp := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "WBPhenotype:"}
			d.datasets2 = append(d.datasets2, data)
			go wbp.update()
			break
		case "fypo":
			d.wg.Add(1)
			fyp := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "FYPO:"}
			d.datasets2 = append(d.datasets2, data)
			go fyp.update()
			break
		case "upheno":
			d.wg.Add(1)
			up := ontology{source: data, d: d, prefixURL: "http://purl.obolibrary.org/obo/", idPrefix: "UPHENO:"}
			d.datasets2 = append(d.datasets2, data)
			go up.update()
			break
		case "bgee":
			d.wg.Add(1)
			b := bgee{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go b.update()
			break
		case "rhea":
			d.wg.Add(1)
			r := rhea{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go r.update()
			break
		case "gwas_study":
			d.wg.Add(1)
			g := gwasStudy{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go g.update()
			break
		case "gwas":
			d.wg.Add(1)
			gw := gwas{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gw.update()
			break
		case "dbsnp":
			d.wg.Add(1)
			db := dbsnp{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go db.update()
			break
		case "intact":
			d.wg.Add(1)
			ia := intact{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ia.update()
			break
		case "diamond_similarity":
			d.wg.Add(1)
			ps := proteinSimilarity{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ps.update()
			break
		case "esm2_similarity":
			d.wg.Add(1)
			es := esm2Similarity{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go es.update()
			break
		case "antibody":
			d.wg.Add(1)
			ab := &antibody{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ab.update()
			break
		case "pubchem":
			d.wg.Add(1)
			pc := &pubchem{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pc.update()
			break
		case "pubchem_activity":
			d.wg.Add(1)
			pca := &pubchemActivity{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pca.update(d)
			break
		case "pubchem_assay":
			d.wg.Add(1)
			pcb := &pubchemAssay{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pcb.update(d)
			break
		case "mondo":
			d.wg.Add(1)
			m := mondo{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go m.update()
			break
		case "hpo":
			d.wg.Add(1)
			h := hpo{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go h.update()
			break
		case "oba":
			d.wg.Add(1)
			ob := oba{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ob.update()
			break
		case "pato":
			d.wg.Add(1)
			pt := pato{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pt.update()
			break
		case "obi":
			d.wg.Add(1)
			ob := obi{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ob.update()
			break
		case "xco":
			d.wg.Add(1)
			xc := xco{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go xc.update()
			break
		case "entrez":
			d.wg.Add(1)
			en := entrez{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go en.update()
			break
		case "refseq":
			d.wg.Add(1)
			rs := refseq{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go rs.update(d.selectedTaxids)
			break
		case "refseq_exon":
			d.wg.Add(1)
			rse := refseqExon{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go rse.update()
			break
		case "icd10cm":
			d.wg.Add(1)
			icd := icd10{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go icd.update()
			break
		case "icd9":
			d.wg.Add(1)
			i9 := icd9{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go i9.update()
			break
		case "mesh":
			d.wg.Add(1)
			m := mesh{source: data, d: d, treeToDescriptor: make(map[string]string)}
			d.datasets2 = append(d.datasets2, data)
			go m.update()
			break
		case "alphafold":
			d.wg.Add(1)
			af := alphafoldProcessor{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go af.update()
			break
		case "rnacentral":
			d.wg.Add(1)
			rc := rnacentralProcessor{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go rc.update()
			break
		case "ncrna_disease":
			d.wg.Add(1)
			nd := ncrnaDisease{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go nd.update()
			break
		case "ncrna_interaction":
			d.wg.Add(1)
			ni := ncrnaInteraction{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ni.update()
			break
		case "ncrna_drug":
			d.wg.Add(1)
			ndr := ncrnaDrug{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ndr.update()
			break
		case "alliance_disease":
			d.wg.Add(1)
			ad := allianceDisease{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ad.update()
			break
		case "alliance_phenotype":
			d.wg.Add(1)
			ap := alliancePhenotype{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ap.update()
			break
		case "wikidata_symptom":
			d.wg.Add(1)
			ws := wikidataSymptom{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ws.update()
			break
		case "wikidata":
			d.wg.Add(1)
			wd := wikidata{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go wd.update()
			break
		case "clinvar":
			d.wg.Add(1)
			cv := clinvarXML{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cv.update()
			break
		case "lipidmaps":
			d.wg.Add(1)
			lm := lipidmaps{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go lm.update()
			break
		case "swisslipids":
			d.wg.Add(1)
			sl := swisslipids{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sl.update()
			break
		case "my_data":

			if len(config.Dataconf[data]["path"]) > 0 {
				d.wg.Add(1)
				m := mydata{source: data, d: d}
				d.datasets2 = append(d.datasets2, data)
				go m.update()
			} else {
				log.Fatal("Missing source path for my_data ")
			}

			break
		case "literature_mappings":
			d.wg.Add(1)
			l := literature{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go l.update()
			break
		case "uniprot_unreviewed":
			d.wg.Add(1)
			u2 := uniprot{source: data, d: d, trembl: true}
			d.datasets2 = append(d.datasets2, data)
			go u2.update(d.selectedTaxids)
			break
		case "chembl":
			// All ChEMBL datasets now use SQLite-based parser (RDF parser removed)
			chemblDatasets := []string{"chembl_document", "chembl_assay", "chembl_activity", "chembl_molecule", "chembl_target", "chembl_cell_line", "chembl_mechanism"}
			for _, chembldata := range chemblDatasets {
				// Check if child dataset should be skipped (already built and source unchanged)
				if !d.forceRebuild && d.shouldSkipDataset(chembldata) {
					log.Printf("Skipping dataset %s (already built and source unchanged)", chembldata)
					continue
				}
				// Clean up child dataset before processing (meta-datasets skip cleanup in Phase 1)
				// This ensures old files with different source IDs are properly removed
				if err := CleanupForIncrementalUpdateFederated(chembldata, config.Appconf["outDir"], config.DatasetNameFederation, config.Dataconf); err != nil {
					log.Printf("Warning: cleanup failed for %s: %v", chembldata, err)
				}
				d.wg.Add(1)
				d.datasets2 = append(d.datasets2, chembldata)
				d.inDatasets[chembldata] = true // Track for edge statistics
				cs := chemblSqlite{source: chembldata, d: d}
				go cs.update()
			}
			break
		case "chembl_document", "chembl_assay", "chembl_activity", "chembl_molecule", "chembl_target", "chembl_cell_line", "chembl_mechanism":
			d.wg.Add(1)
			d.datasets2 = append(d.datasets2, data)
			cs := chemblSqlite{source: data, d: d}
			go cs.update()
			break
		case "gencc":
			d.wg.Add(1)
			gc := gencc{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gc.update()
			break
		case "vega":
			d.wg.Add(1)
			vg := vega{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go vg.update()
			break
		case "chip_atlas_tfbs":
			d.wg.Add(1)
			ca := chipAtlasTfbs{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ca.update()
			break
		case "wikipathways":
			d.wg.Add(1)
			wp := wikipathways{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go wp.update()
			break
		case "dbvar":
			d.wg.Add(1)
			dv := dbvar{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go dv.update()
			break
		case "gnomad_sv":
			d.wg.Add(1)
			gs := gnomadSv{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gs.update()
			break
		case "goa":
			d.wg.Add(1)
			ga := goa{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ga.update()
			break
		case "clingen_gene_validity":
			d.wg.Add(1)
			cgv := clingenGeneValidity{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cgv.update()
			break
		case "clingen_dosage":
			d.wg.Add(1)
			cds := clingenDosage{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cds.update()
			break
		case "clingen_variant":
			d.wg.Add(1)
			cvr := clingenVariant{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cvr.update()
			break
		case "generif":
			d.wg.Add(1)
			grf := generif{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go grf.update()
			break
		case "depmap":
			d.wg.Add(1)
			dm := depmap{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			if _, exists := config.Dataconf["depmap_dependency"]; exists {
				d.datasets2 = append(d.datasets2, "depmap_dependency")
			}
			go dm.update()
			break
		case "depmap_dependency":
			// Processed by the depmap parser, skip standalone processing
			break
		case "gnomad_constraint":
			d.wg.Add(1)
			gc := gnomadConstraint{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gc.update()
			break
		case "bindingdb":
			d.wg.Add(1)
			bdb := bindingdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go bdb.update()
			break
		case "ctd":
			d.wg.Add(1)
			ctdParser := ctd{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ctdParser.update()
			break
		case "drugcentral":
			d.wg.Add(1)
			dctrl := drugcentral{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go dctrl.update()
			break
		case "faers":
			d.wg.Add(1)
			faersParser := faers{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go faersParser.update()
			break
		case "panelapp":
			d.wg.Add(1)
			pa := panelapp{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			if _, exists := config.Dataconf["panelapp_gene"]; exists {
				d.datasets2 = append(d.datasets2, "panelapp_gene")
			}
			go pa.update()
			break
		case "panelapp_gene":
			// Produced by the panelapp parser; skip standalone processing.
			break
		case "mavedb":
			d.wg.Add(1)
			mv := mavedb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go mv.update()
			break
		case "pharmgkb":
			d.wg.Add(1)
			pgkb := pharmgkb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			// Also add subsidiary datasets to tracking
			if _, exists := config.Dataconf["pharmgkb_gene"]; exists {
				d.datasets2 = append(d.datasets2, "pharmgkb_gene")
			}
			if _, exists := config.Dataconf["pharmgkb_clinical"]; exists {
				d.datasets2 = append(d.datasets2, "pharmgkb_clinical")
			}
			if _, exists := config.Dataconf["pharmgkb_variant"]; exists {
				d.datasets2 = append(d.datasets2, "pharmgkb_variant")
			}
			if _, exists := config.Dataconf["pharmgkb_guideline"]; exists {
				d.datasets2 = append(d.datasets2, "pharmgkb_guideline")
			}
			if _, exists := config.Dataconf["pharmgkb_pathway"]; exists {
				d.datasets2 = append(d.datasets2, "pharmgkb_pathway")
			}
			go pgkb.update()
			break
		case "pharmgkb_gene", "pharmgkb_clinical", "pharmgkb_variant", "pharmgkb_guideline", "pharmgkb_pathway", "pharmgkb_var_annotation":
			// These are processed by the pharmgkb parser, skip standalone processing
			break
		case "hpa":
			d.wg.Add(1)
			h := hpa{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			for _, child := range []string{"hpa_expression", "hpa_pathology", "hpa_antibody"} {
				if _, exists := config.Dataconf[child]; exists {
					d.datasets2 = append(d.datasets2, child)
				}
			}
			go h.update()
			break
		case "hpa_expression", "hpa_pathology", "hpa_antibody":
			// Processed by the hpa parser, skip standalone processing
			break
		case "biogrid":
			d.wg.Add(1)
			bg := biogrid{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go bg.update()
			break
		case "bao":
			d.wg.Add(1)
			ba := bao{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ba.update()
			break
		case "msigdb":
			d.wg.Add(1)
			ms := msigdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ms.update()
			break
		case "gnomad_variant":
			d.wg.Add(1)
			gv := gnomadVariant{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gv.update()
			break
		case "alphamissense":
			d.wg.Add(1)
			am := alphamissense{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go am.update()
			break
		case "alphamissense_aa":
			d.wg.Add(1)
			ama := alphamissenseAA{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ama.update()
			break
		case "alphamissense_transcript":
			d.wg.Add(1)
			amt := alphamissenseTranscript{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go amt.update()
			break
		case "conservation":
			d.wg.Add(1)
			cons := conservation{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cons.update()
			break
		case "revel":
			d.wg.Add(1)
			rev := revel{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go rev.update()
			break
		case "esm1b":
			d.wg.Add(1)
			es := esm1b{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go es.update()
			break
		case "saprot":
			d.wg.Add(1)
			sp := saprot{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sp.update()
			break
		case "cellxgene":
			d.wg.Add(1)
			cxg := cellxgene{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			// Also add cellxgene_celltype to tracking (processed by cellxgene parser)
			if _, exists := config.Dataconf["cellxgene_celltype"]; exists {
				d.datasets2 = append(d.datasets2, "cellxgene_celltype")
			}
			go cxg.update()
			break
		case "cellxgene_celltype":
			// Processed by the cellxgene parser, skip standalone processing
			break
		case "scxa":
			d.wg.Add(1)
			sx := scxa{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sx.update()
			break
		case "scxa_expression":
			d.wg.Add(1)
			sxe := scxaExpression{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sxe.update()
			break
		case "orphanet":
			d.wg.Add(1)
			orph := orphanet{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go orph.update()
			break
		case "gtopdb":
			d.wg.Add(1)
			gtp := gtopdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			// Also add subsidiary datasets to tracking
			if _, exists := config.Dataconf["gtopdb_ligand"]; exists {
				d.datasets2 = append(d.datasets2, "gtopdb_ligand")
			}
			if _, exists := config.Dataconf["gtopdb_interaction"]; exists {
				d.datasets2 = append(d.datasets2, "gtopdb_interaction")
			}
			go gtp.update()
			break
		case "gtopdb_ligand", "gtopdb_interaction":
			// These are processed by the gtopdb parser, skip standalone processing
			break
		case "civic":
			d.wg.Add(1)
			cv := civic{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			// Also add subsidiary datasets to tracking
			if _, exists := config.Dataconf["civic_variant"]; exists {
				d.datasets2 = append(d.datasets2, "civic_variant")
			}
			if _, exists := config.Dataconf["civic_evidence"]; exists {
				d.datasets2 = append(d.datasets2, "civic_evidence")
			}
			if _, exists := config.Dataconf["civic_assertion"]; exists {
				d.datasets2 = append(d.datasets2, "civic_assertion")
			}
			go cv.update()
			break
		case "civic_variant", "civic_evidence", "civic_assertion":
			// These are processed by the civic parser, skip standalone processing
			break
		case "intogen":
			d.wg.Add(1)
			ig := intogen{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ig.update()
			break
		case "cellosaurus":
			d.wg.Add(1)
			cs := cellosaurus{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cs.update()
			break
		case "collectri":
			d.wg.Add(1)
			ct := collectri{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ct.update()
			break
		case "signor":
			d.wg.Add(1)
			sig := signor{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sig.update()
			break
		case "corum":
			d.wg.Add(1)
			cor := corum{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cor.update()
			break
		case "cellphonedb":
			d.wg.Add(1)
			cpdb := cellphonedb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cpdb.update()
			break
		case "spliceai":
			d.wg.Add(1)
			sai := spliceai{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go sai.update()
			break
		case "mirdb":
			d.wg.Add(1)
			mdb := mirdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go mdb.update()
			break
		case "brenda":
			d.wg.Add(1)
			br := brenda{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go br.update()
			// Automatically add child datasets
			if _, exists := config.Dataconf["brenda_kinetics"]; exists {
				d.datasets2 = append(d.datasets2, "brenda_kinetics")
				d.wg.Add(1)
				bk := brendaKinetics{source: "brenda_kinetics", d: d}
				go bk.update()
			}
			if _, exists := config.Dataconf["brenda_inhibitor"]; exists {
				d.datasets2 = append(d.datasets2, "brenda_inhibitor")
				d.wg.Add(1)
				bi := brendaInhibitor{source: "brenda_inhibitor", d: d}
				go bi.update()
			}
			break
		case "brenda_kinetics":
			d.wg.Add(1)
			bk := brendaKinetics{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go bk.update()
			break
		case "brenda_inhibitor":
			d.wg.Add(1)
			bi := brendaInhibitor{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go bi.update()
			break
		case "pdb":
			d.wg.Add(1)
			pdbParser := pdb{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pdbParser.update()
			break
		case "fantom5_promoter":
			d.wg.Add(1)
			f5 := fantom5{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			// Also add child datasets to tracking
			if _, exists := config.Dataconf["fantom5_enhancer"]; exists {
				d.datasets2 = append(d.datasets2, "fantom5_enhancer")
			}
			if _, exists := config.Dataconf["fantom5_gene"]; exists {
				d.datasets2 = append(d.datasets2, "fantom5_gene")
			}
			go f5.update()
			break
		case "fantom5_enhancer", "fantom5_gene":
			// These are processed by the fantom5_promoter parser, skip standalone processing
			break
		case "jaspar":
			d.wg.Add(1)
			jp := jaspar{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go jp.update()
			break
		case "encode_ccre":
			d.wg.Add(1)
			ec := encode_ccre{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ec.update()
			break
		case "gnomad_rmc":
			d.wg.Add(1)
			gr := gnomadRmc{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gr.update()
			break
		case "gnomad_gnocchi":
			d.wg.Add(1)
			gg := gnomadGnocchi{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gg.update()
			break
		case "repeat":
			d.wg.Add(1)
			rp := repeat{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go rp.update()
			break
		case "pangolin":
			d.wg.Add(1)
			pg := pangolin{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go pg.update()
			break
		case "cadd":
			d.wg.Add(1)
			cd := cadd{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go cd.update()
			break
		case "gpn_star":
			d.wg.Add(1)
			gm := gpnStar{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gm.update()
			break
		case "jaspar_tfbs":
			d.wg.Add(1)
			jt := jasparTfbs{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go jt.update()
			break
		case "gtex":
			d.wg.Add(1)
			gx := gtex{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go gx.update()
			break
		case "gtex_egene":
			d.wg.Add(1)
			ge := gtexEgene{source: data, d: d}
			d.datasets2 = append(d.datasets2, data)
			go ge.update()
			break
		default:
			log.Fatal("ERROR Unrecognized dataset ->" + data)
		}
	}

	sort.Strings(d.datasets2)

	for i, data := range d.datasets2 {
		fmt.Print(strconv.Itoa(i)+"-", data, " ")
	}
	fmt.Println("")

	d.progWg.Add(1)
	go func() {
		defer d.progWg.Done()
		d.showProgres()
	}()

	d.wg.Wait()
	d.progWg.Wait()

	// Close bucket writers and wait for them to finish
	var bucketLines uint64
	if d.bucketPool != nil && len(bucketConfigs) > 0 {
		log.Println("Closing bucket writers...")
		d.bucketPool.Close()
		d.bucketWg.Wait()
		log.Println("Bucket writers closed")

		// Validate that all created bucket files actually exist on disk
		// This helps diagnose race conditions or file creation issues
		if missingCount := d.bucketPool.ValidateCreatedFiles(); missingCount > 0 {
			log.Printf("Warning: %d bucket files marked as created but missing - check for race conditions", missingCount)
		}

		// Sort all bucket files
		log.Println("Sorting bucket files...")
		concatStart := time.Now()
		sortDurations, sortErr := SortAllBuckets(d.bucketPool, 0) // 0 uses BucketSortWorkers from config
		if sortErr != nil {
			log.Printf("Error sorting buckets: %v", sortErr)
		}

		// Concatenate buckets and move to index directory (federated)
		log.Println("Concatenating bucket files across federations...")
		bucketStats, err := ConcatenateBucketsFederated(d.bucketPool, config.Appconf["outDir"], chunkIdx, d.datasetState)
		concatDuration := time.Since(concatStart)
		if err != nil {
			log.Printf("Error concatenating buckets: %v", err)
		}
		if bucketStats != nil {
			bucketLines = bucketStats.TotalLines
			// Add entry stats for all datasets from concatenation counts
			// This is the accurate post-deduplication count
			for datasetName, lineCount := range bucketStats.PerDataset {
				d.addKVStat(datasetName, lineCount)
			}
			// Only datasets whose own parser ran in this run may replace their
			// stats. Cross-dataset writes (msigdb -> go, old mirdb -> hgnc) only
			// represent a subset of the target's edges and must not clobber it.
			d.applyEdgeStats(concatDuration, mergeDurations(sortDurations, bucketStats.PerDatasetDuration), true)
		}

		// Handle "merge only" datasets (status=processed, bucket files exist but not in pool)
		// IMPORTANT: Exclude datasets that are already in the pool - they were just merged above
		// This prevents double-processing which causes sorted file corruption
		poolDatasets := make(map[string]bool)
		for _, writer := range d.bucketPool.GetBucketWriters() {
			poolDatasets[writer.config.DatasetName] = true
		}

		mergeOnlyDatasets := []string{}
		for _, dsName := range d.getMergeOnlyDatasets() {
			if !poolDatasets[dsName] {
				mergeOnlyDatasets = append(mergeOnlyDatasets, dsName)
			} else {
				log.Printf("Skipping %s for merge-only (already merged from pool)", dsName)
			}
		}

		if len(mergeOnlyDatasets) > 0 {
			log.Printf("Processing %d 'merge only' datasets...", len(mergeOnlyDatasets))
			for _, dsName := range mergeOnlyDatasets {
				// Check if dataset is already merged (crash recovery case)
				if d.datasetState != nil && d.datasetState.GetDatasetStatus(dsName) == StatusMerged {
					log.Printf("Skipping %s for merge-only (already merged from previous run)", dsName)
					continue
				}

				// Determine federation-specific index directory for this dataset
				dsFederation := config.GetFederationByName(dsName)
				dsIndexDir := filepath.Join(config.Appconf["outDir"], dsFederation, "index")

				// Sort existing bucket files
				// Use global BucketSortMethod setting (no per-dataset override)
				isDerived := false
				useUnixSort := BucketSortMethod == "unix"
				if props, ok := config.Dataconf[dsName]; ok {
					_, hasPath := props["path"]
					isDerived = !hasPath
				}
				if err := SortBucketsForDataset(dsName, dsIndexDir, isDerived, 0, useUnixSort); err != nil {
					log.Printf("Warning: error sorting merge-only dataset %s: %v", dsName, err)
					continue
				}
				// Concatenate
				log.Printf("Concatenating bucket files for %s...", dsName)
				lines, err := ConcatenateBucketsForDataset(dsName, dsIndexDir, isDerived, chunkIdx)
				if err != nil {
					log.Printf("Warning: error concatenating merge-only dataset %s: %v", dsName, err)
					continue
				}
				bucketLines += lines
				d.addKVStat(dsName, lines)
				log.Printf("Merged %s: %d lines", dsName, lines)

				// Mark as merged and save state immediately for crash recovery
				if d.datasetState != nil {
					d.datasetState.MarkDatasetsMerged([]string{dsName})
					if saveErr := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); saveErr != nil {
						log.Printf("Warning: failed to save merged state for %s: %v", dsName, saveErr)
					}
				}
			}
		}

		log.Printf("Bucket processing complete (%d lines after deduplication)", bucketLines)
	}

	// Total lines comes from bucket system (all data routes through buckets now)
	totalkv := bucketLines

	log.Println("Data update process completed. Making last merges...")
	// send finish signal to bmerge
	mergeGateCh <- mergeInfo{
		close: true,
		level: 1,
	}

	wgBmerge.Wait()

	// Save dataset state for incremental updates
	// Note: Each dataset is now marked as "merged" immediately after its merge completes
	// (in ConcatenateBucketsParallel and merge-only loop) for crash recovery.
	// This final save ensures any remaining state updates are persisted.
	if d.datasetState != nil {
		// Safety net: mark any remaining "processed" datasets as merged
		// This handles edge cases where individual marking might have been missed
		d.datasetState.MarkAllProcessedAsMerged()

		// Ensure source URLs are set for all datasets
		for _, datasetName := range d.datasets2 {
			sourceURL := ""
			if props, ok := config.Dataconf[datasetName]; ok {
				sourceURL = props["path"]
			}
			if sourceURL != "" {
				if info := d.datasetState.GetDatasetInfo(datasetName); info != nil {
					info.SourceURL = sourceURL
				}
			}
		}

		if err := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); err != nil {
			log.Printf("Warning: failed to save dataset state: %v", err)
		}
	}

	log.Println("All done.")

	return d.totalParsedEntry, totalkv

}

// applyEdgeStats records the forward/reverse line counts accumulated by the
// bucket writers in this run.
//
// onlyParsed=true is the normal path: a dataset's statistics are replaced only
// if its own parser completed in this run. Some parsers write edges attributed
// to another dataset (e.g. msigdb writes GO terms from GO's dataset id); those
// counters are a subset of the target's edges and would otherwise wipe the
// target's real statistics. Datasets that were not rebuilt keep their previous
// numbers.
//
// onlyParsed=false is used by the resume path, where every bucket file belongs
// to a dataset parsed in the interrupted run.
//
// For datasets that are replaced, both maps are assigned even when empty, so a
// dataset that now produces no edges does not keep stale counters.
// markParsedDataset records that a dataset's own parser ran in this run. Most
// datasets report progress under their own name; composite parsers such as CTD
// write several datasets and call this for the children.
func (d *DataUpdate) markParsedDataset(name string) {
	if name == "" {
		return
	}
	d.parsedMu.Lock()
	d.parsedDatasets[name] = true
	d.parsedMu.Unlock()
}

func (d *DataUpdate) isParsedDataset(name string) bool {
	d.parsedMu.Lock()
	defer d.parsedMu.Unlock()
	return d.parsedDatasets[name]
}

// mergeDurations adds two per-dataset duration maps (e.g. sort + concatenate).
func mergeDurations(a, b map[string]time.Duration) map[string]time.Duration {
	out := make(map[string]time.Duration, len(a)+len(b))
	for name, duration := range a {
		out[name] += duration
	}
	for name, duration := range b {
		out[name] += duration
	}
	return out
}

func (d *DataUpdate) applyEdgeStats(concatDuration time.Duration, perDatasetDuration map[string]time.Duration, onlyParsed bool) {
	if d.datasetState == nil || d.bucketPool == nil {
		return
	}

	forwardStats := d.bucketPool.GetForwardXrefStats()
	reverseStats := d.bucketPool.GetReverseXrefStats()

	allDatasetsWithStats := make(map[string]bool, len(forwardStats)+len(reverseStats))
	for datasetName := range forwardStats {
		allDatasetsWithStats[datasetName] = true
	}
	for datasetName := range reverseStats {
		allDatasetsWithStats[datasetName] = true
	}
	if onlyParsed {
		// Include parsed datasets that produced no edges at all, so a rebuild
		// that now yields nothing clears its old counters instead of leaving
		// them behind.
		for datasetName := range d.parsedDatasets {
			allDatasetsWithStats[datasetName] = true
		}
	}

	var skippedNames []string
	for datasetName := range allDatasetsWithStats {
		if onlyParsed && !d.isParsedDataset(datasetName) {
			skippedNames = append(skippedNames, datasetName)
			continue
		}

		forwardEdges := make(map[string]int64, len(forwardStats[datasetName]))
		for target, count := range forwardStats[datasetName] {
			forwardEdges[target] = int64(count)
		}
		reverseEdges := make(map[string]int64, len(reverseStats[datasetName]))
		for target, count := range reverseStats[datasetName] {
			reverseEdges[target] = int64(count)
		}

		d.datasetState.SetForwardEdges(datasetName, forwardEdges)
		d.datasetState.SetReverseEdges(datasetName, reverseEdges)

		// Prefer this dataset's own concatenation time. The fallback (whole-run
		// duration) only applies to parsed datasets that produced no stats.
		duration := concatDuration
		if perDataset, ok := perDatasetDuration[datasetName]; ok {
			duration = perDataset
		}
		d.datasetState.SetPostProcessDuration(datasetName, duration)
	}

	if len(skippedNames) > 0 {
		sort.Strings(skippedNames)
		log.Printf("Edge stats: kept previous counters for %d dataset(s) not rebuilt in this run: %v", len(skippedNames), skippedNames)
	}
}

func (d *DataUpdate) showProgres() {

	latestProg := map[string]progressInfo{}
	var result strings.Builder

	for info := range d.progChan {

		alldone := false
		latestProg[info.dataset] = *info

		// Two-phase state tracking:
		// Phase 1: Mark as "processed" when dataset finishes writing bucket files
		// Phase 2: Mark as "merged" after successful merge (done in Update() after wgBmerge.Wait())
		// This ensures: if merge fails, next run can skip processing and just re-merge
		// Record datasets whose parser actually ran. Cross-dataset writes (e.g.
		// msigdb writing GO terms from GO's id) must not replace the target's
		// statistics with just the subset they contributed in this run.
		if info.done && !info.mergeOnly {
			d.markParsedDataset(info.dataset)
		}

		if info.done && d.datasetState != nil {
			// Skip state update for merge-only datasets - they're already processed
			// and we don't want to overwrite their build_duration from the original run
			if !info.mergeOnly {
				sourceURL := ""
				if props, ok := config.Dataconf[info.dataset]; ok {
					sourceURL = props["path"]
				}
				d.datasetState.MarkDatasetProcessed(info.dataset, time.Since(d.start))
				if sourceURL != "" {
					if dsInfo := d.datasetState.GetDatasetInfo(info.dataset); dsInfo != nil {
						dsInfo.SourceURL = sourceURL
					}
				}
				if err := SaveDatasetState(d.datasetState, config.Appconf["outDir"]); err != nil {
					log.Printf("Warning: failed to save state for %s: %v", info.dataset, err)
				}
			}
		}

		if len(d.datasets2) == len(latestProg) {
			alldone = true
			elapsed := int64(time.Since(d.start).Seconds())
			result.Reset()
			result.WriteString("\r")
			result.WriteString("Processing...Elapsed ")
			result.WriteString(strconv.FormatInt(elapsed, 10))
			result.WriteString("s")
			for i, ds := range d.datasets2 {

				result.WriteString(" ")
				if len(d.datasets2) > 7 {
					result.WriteString("d")
					result.WriteString(strconv.FormatInt(int64(i), 10))
				} else {
					result.WriteString(latestProg[ds].dataset)
				}
				result.WriteString(":")
				if latestProg[ds].done {
					result.WriteString("DONE")
				} else if latestProg[ds].waiting {
					result.WriteString("Waiting")
					alldone = false
				} else {
					//result.WriteString(string(latestProg[ds].currentKBPerSec))
					alldone = false
					result.WriteString(strconv.FormatInt(latestProg[ds].currentKBPerSec, 10))
					delete(latestProg, ds)
				}

			}
			if alldone {
				close(d.progChan)
				result.WriteString(" KB/s")
				fmt.Printf(result.String())
				fmt.Println("")
				return
			}

			result.WriteString(" KB/s")
			fmt.Printf(result.String())

		}

	}

}

func (d *DataUpdate) addKVStat(source string, total uint64) {
	// This function is now deprecated - TotalEdges is auto-calculated
	// from ForwardEdges + ReverseEdges in SetForwardEdges/SetReverseEdges
	// Kept for backward compatibility with any code that might call it
	_ = source
	_ = total
}

// shouldSkipDataset checks if a dataset should be skipped because it was already built
// and the source hasn't changed. Returns true if the dataset should be skipped.
// needsMergeOnly checks if a dataset was already processed but not yet merged
// Such datasets should skip parsing but still be included in the merge phase
func (d *DataUpdate) needsMergeOnly(datasetName string) bool {
	if d.forceRebuild {
		return false // Force mode - always re-process
	}

	if d.datasetState == nil {
		return false
	}

	info := d.datasetState.GetDatasetInfo(datasetName)
	if info == nil {
		return false
	}

	return info.Status == StatusProcessed
}

// getMergeOnlyDatasets returns datasets in datasets2 that only need merge (status=processed)
func (d *DataUpdate) getMergeOnlyDatasets() []string {
	var result []string
	if d.datasetState == nil {
		return result
	}

	for _, dsName := range d.datasets2 {
		info := d.datasetState.GetDatasetInfo(dsName)
		if info != nil && info.Status == StatusProcessed {
			result = append(result, dsName)
		}
	}
	return result
}

func (d *DataUpdate) shouldSkipDataset(datasetName string) bool {
	// Force mode - never skip
	if d.forceRebuild {
		log.Printf("Force rebuild enabled for %s", datasetName)
		return false
	}

	if d.datasetState == nil {
		return false // No state - must build
	}

	// Check if dataset was previously built
	lastBuild := d.datasetState.GetDatasetInfo(datasetName)
	if lastBuild == nil {
		// First build - fetch and store source info for future comparisons
		changeInfo, _ := CheckSourceChanged(datasetName, nil)
		if changeInfo != nil {
			d.storeSourceChangeInfo(datasetName, changeInfo)
		}
		return false // Never built - must build
	}

	// "processed" datasets are handled by needsMergeOnly(), not here
	// They should NOT be skipped, but also should not reach the parser
	if lastBuild.Status == StatusProcessed {
		return false // Don't skip - needsMergeOnly will handle it
	}

	// If status is "processing" (interrupted), must rebuild
	if lastBuild.Status == StatusProcessing {
		log.Printf("Dataset %s was interrupted during processing, will rebuild", datasetName)
		return false
	}

	// If status is empty, dataset was never actually built from source
	// (may have entries from other datasets' contributions but not from own source)
	if lastBuild.Status == "" {
		log.Printf("Dataset %s has no build status (never built from source), will build", datasetName)
		return false
	}

	// Check if source has changed
	changeInfo, err := CheckSourceChanged(datasetName, lastBuild)
	if err != nil {
		// Error checking source - rebuild to be safe
		log.Printf("Error checking source for %s: %v, will rebuild", datasetName, err)
		return false
	}

	// Handle local files specially
	if changeInfo.SourceType == SourceTypeLocal {
		log.Printf("Dataset %s uses local files and was already built at %s. Use --force to rebuild.",
			datasetName, lastBuild.LastBuildTime.Format(time.RFC3339))
		return true
	}

	// If source type is unknown (no config), skip if already built
	// This allows incremental updates to work without requiring source config for every dataset
	if changeInfo.SourceType == SourceTypeUnknown {
		log.Printf("No source config for %s, skipping (already built at %s)",
			datasetName, lastBuild.LastBuildTime.Format(time.RFC3339))
		return true
	}

	if changeInfo.HasChanged {
		log.Printf("Source changed for %s (method=%s)", datasetName, changeInfo.CheckMethod)
		// Store the new source info for later state update
		d.storeSourceChangeInfo(datasetName, changeInfo)
		return false // Source changed - must rebuild
	}

	// Source unchanged - can skip
	log.Printf("Source unchanged for %s, skipping", datasetName)
	return true

}

// storeSourceChangeInfo stores source change info for later state update
func (d *DataUpdate) storeSourceChangeInfo(datasetName string, changeInfo *SourceChangeInfo) {
	if d.datasetState == nil {
		return
	}

	// Update or create the dataset build info with source info
	info := d.datasetState.GetDatasetInfo(datasetName)
	if info == nil {
		info = &DatasetBuildInfo{
			DatasetName: datasetName,
		}
	}

	// Store source information for next comparison
	if changeInfo.SourceURL != "" {
		info.SourceURL = changeInfo.SourceURL
	}
	if !changeInfo.NewDate.IsZero() {
		info.SourceDate = changeInfo.NewDate
	}
	if changeInfo.NewSize > 0 {
		info.SourceSize = changeInfo.NewSize
	}
	if changeInfo.NewETag != "" {
		info.SourceETag = changeInfo.NewETag
	}
	if changeInfo.NewVersion != "" {
		info.SourceVersion = changeInfo.NewVersion
	}

	d.datasetState.UpdateDatasetInfo(info)
}

func (d *DataUpdate) addProp3(key, from string, attr []byte) {

	key = strings.TrimSpace(key)

	if len(key) == 0 || len(from) == 0 || len(attr) <= 2 { // empty attr {}
		return
	}

	// Get dataset name for directory naming
	datasetName := GetDatasetName(from)
	if datasetName == "" {
		datasetName = "unknown"
	}

	kup := strings.ToUpper(key)

	// Panic on keys that exceed LMDB max key size - fix the data source instead of silently skipping
	if len(kup) > LMDBMaxKeySize {
		preview := kup
		if len(preview) > 200 {
			preview = preview[:200] + "..."
		}
		panic(fmt.Sprintf("addProp3: key too long (%d > %d bytes) - fix data source! from=%s key=%s",
			len(kup), LMDBMaxKeySize, from, preview))
	}

	line := kup + tab + from + tab + string(attr) + tab + textStoreID

	// Add dummy sort values only for datasets with sorting configured
	// This ensures entries have same field count as xrefs with sort levels
	line += GetDummySortValues(datasetName)

	// Route through bucket system (always available, auto-creates configs for all datasets)
	// Target is "entry" for properties (dataset ID -1)
	if !d.bucketPool.WriteForward(from, datasetName, kup, line, "entry") {
		log.Printf("ERROR: addProp3 bucket write failed for dataset %s key %s", datasetName, kup)
	}
}

func (d *DataUpdate) addXref(key string, from string, value string, valueFrom string, isLink bool) {
	// Backward compatible - calls new function with empty evidence
	d.addXrefWithEvidence(key, from, value, valueFrom, isLink, "")
}

// Text-search relevance tiers, written into the priority field (7) of text
// links. The textsearch bucket sorts each key's entries by this field, and the
// merge preserves that order (stable sort), so lower-valued (exact) tiers rank
// ahead of partial-word matches and survive the result cap. Values are chosen
// so that "0" < "1" lexically (the bucket sorts field 7 as a string).
const (
	textTierName    = "0" // key equals the primary name (or its hyphen-normalized form)
	textTierSynonym = "1" // key equals a synonym (or its hyphen-normalized form)
	textTierWord    = "2" // key is one significant word within a name/synonym
)

// searchDashes is the set of hyphen/dash runes treated as word separators and
// normalized to spaces for hyphen-insensitive text search.
const searchDashes = "-‐‑‒–—"

var searchHyphenReplacer = strings.NewReplacer(
	"-", " ", "‐", " ", "‑", " ", "‒", " ", "–", " ", "—", " ",
)

// searchWordSep splits on whitespace AND hyphen/dash, so a hyphenated token
// like "anti-NMDA" also yields "anti" and "NMDA".
func searchWordSep(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(searchDashes, r)
}

// normalizeSearchHyphens replaces hyphen/dash runs with single spaces and
// collapses whitespace. Fast-path returns the input unchanged when no dash is
// present.
func normalizeSearchHyphens(s string) string {
	if !strings.ContainsAny(s, searchDashes) {
		return s
	}
	return strings.Join(strings.Fields(searchHyphenReplacer.Replace(s)), " ")
}

// indexSearchText registers free-text search keys (text-link dataset
// textLinkID -> id) for an entry's name/synonym phrases, so it is findable by
// full phrase and by significant word.
//
// Hyphen handling is ADDITIVE and index-side only: every original key is kept
// and a hyphen-normalized variant is added, so "anti-NMDA receptor
// encephalitis" and "anti NMDA receptor encephalitis" both resolve. The query
// path is unchanged (exact uppercase key lookup), so hyphenated identifier
// lookups like "HLA-A" are unaffected — only recall increases.
//
// For each phrase it emits: the full phrase key, its hyphen-normalized variant
// (when different), each whitespace-split word (internal hyphen kept, original
// behavior) and each hyphen-split sub-word — filtered to len >= minLen and not
// a stop word (isStop may be nil).
func (d *DataUpdate) indexSearchText(source, textLinkID, id string, phrases []string, minLen int, isStop func(string) bool) {
	name := make(map[string]bool) // keys equal to the primary name (phrases[0])
	syn := make(map[string]bool)  // keys equal to a synonym (phrases[1:])
	word := make(map[string]bool) // individual significant words
	addPhrase := func(p string, full map[string]bool) {
		full[p] = true // full phrase key
		if n := normalizeSearchHyphens(p); n != p && n != "" {
			full[n] = true // hyphen-insensitive full phrase is still a full match
		}
		// whitespace split, trim edge punctuation incl hyphen (keeps internal
		// hyphen, e.g. "anti-NMDA"); plus hyphen-split sub-words ("anti","NMDA").
		add := func(w string) {
			if len(w) >= minLen && (isStop == nil || !isStop(w)) {
				word[w] = true
			}
		}
		for _, w := range strings.Fields(p) {
			add(strings.Trim(w, ",.;:'\"()-"))
		}
		for _, w := range strings.FieldsFunc(p, searchWordSep) {
			add(strings.Trim(w, ",.;:'\"()"))
		}
	}
	for i, p := range phrases {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if i == 0 {
			addPhrase(p, name) // phrases[0] is the primary name
		} else {
			addPhrase(p, syn)
		}
	}
	// Relevance tier written into the priority field (7): the textsearch bucket
	// sorts each key's entries by it (-k7,7) and the merge keeps that order
	// (stable sort), so the term whose primary NAME matches leads, then synonym
	// matches, then partial word matches — and the exact term survives the
	// result cap instead of being buried. Precedence per key: name > synonym >
	// word (a key promoted to a higher tier is not re-emitted at a lower one).
	for k := range name {
		d.addTextLinkWithPriority(k, textLinkID, id, source, textTierName)
	}
	for k := range syn {
		if name[k] {
			continue
		}
		d.addTextLinkWithPriority(k, textLinkID, id, source, textTierSynonym)
	}
	for k := range word {
		if name[k] || syn[k] {
			continue
		}
		d.addTextLinkWithPriority(k, textLinkID, id, source, textTierWord)
	}
}

// addXrefWithEvidence adds cross-reference with optional evidence code
// evidence: Optional evidence/quality metadata (e.g., "TAS", "IEA" for Reactome)
func (d *DataUpdate) addXrefWithEvidence(key string, from string, value string, valueFrom string, isLink bool, evidence string) {
	// Delegate to the full function with empty relationship
	d.addXrefFull(key, from, value, valueFrom, isLink, evidence, "")
}

// addXrefWithRelationship adds cross-reference with relationship type
// relationship: Type of relationship between entities (e.g., "Related pseudogene" for Entrez gene_group)
func (d *DataUpdate) addXrefWithRelationship(key string, from string, value string, valueFrom string, isLink bool, relationship string) {
	// Delegate to the full function with empty evidence
	d.addXrefFull(key, from, value, valueFrom, isLink, "", relationship)
}

// =============================================================================
// SORT LEVEL SYSTEM FOR REVERSE XREF ORDERING
// =============================================================================
// When querying reverse xrefs (e.g., UBERON >> bgee), results can be sorted by
// multiple levels: species priority, expression score, etc.
// Sort level values are appended to xref lines, used for sorting, then stripped.

// SortLevelType defines the type of sort level
type SortLevelType string

const (
	SortLevelSpeciesPriority  SortLevelType = "speciesPriority"
	SortLevelExpressionScore  SortLevelType = "expressionScore"
	SortLevelCellCount        SortLevelType = "cellCount"
	SortLevelInteractionScore SortLevelType = "interactionScore"

	// Semantic aliases - reuse existing logic with meaningful names
	// pChembl uses expressionScore logic: 100-score inversion, %06.2f format
	// pChembl range 0-14 fits within 0-100, higher pChembl = stronger binding = sorts first
	SortLevelPchemblScore SortLevelType = "expressionScore"
	// Phase uses interactionScore logic: 1000-score inversion, %04d format
	// Use PhaseToSortScore() to convert phase string to 0-1000 int first
	SortLevelPhaseScore SortLevelType = "interactionScore"

	// Publication date: newest first. Pass {"date":"YYYY-MM-DD"} to
	// ComputeSortLevelValue; inverts YYYYMMDD so the most recent sorts first.
	SortLevelPublicationDate SortLevelType = "publicationDate"

	// Distance: smallest first (ascending). Unlike the score-based levels above
	// this is NOT inverted — a smaller genomic distance means a nearer neighbor
	// and should sort first. Pass {"distance":int64} to ComputeSortLevelValue;
	// the value is zero-padded to a fixed width so lexical-ascending == numeric
	// ascending. Used by entrez neighborentrez (distance between adjacent genes).
	SortLevelDistance SortLevelType = "distance"
)

// distanceSortWidth is the zero-pad width for SortLevelDistance values.
// Genomic distances on a chromosome fit well within 12 digits (max human
// chromosome ~250M bp); distances at/over this cap (or missing) sort last.
const distanceSortWidth = 12
const distanceSortMax = int64(999999999999) // 12 nines, sorts last

// PhaseToSortScore converts clinical trial phase to sortable integer (0-1000)
// Higher phases (more advanced) get higher scores, which invert to lower sort values
// PHASE4 (approved) sorts first, NA/unknown sorts last
func PhaseToSortScore(phase string) int {
	phaseUpper := strings.ToUpper(strings.TrimSpace(phase))
	switch {
	case strings.Contains(phaseUpper, "PHASE4") || phaseUpper == "4":
		return 1000
	case strings.Contains(phaseUpper, "PHASE3") || phaseUpper == "3":
		return 750
	case strings.Contains(phaseUpper, "PHASE2") || phaseUpper == "2":
		return 500
	case strings.Contains(phaseUpper, "PHASE1") || phaseUpper == "1":
		return 250
	default:
		return 0 // NA, NOT_APPLICABLE, empty, or unknown phases sort last
	}
}

// ComputeSortLevelValue computes the string value for a sort level
// All values are formatted for ascending lexicographic sort
func ComputeSortLevelValue(levelType SortLevelType, params map[string]interface{}) string {
	switch levelType {
	case SortLevelSpeciesPriority:
		// taxID -> priority string (01=human, 02=mouse, etc.)
		if taxID, ok := params["taxID"].(string); ok {
			return getModelSpeciesPriority(taxID)
		}
		return "99"
	case SortLevelExpressionScore:
		// Invert score so higher scores sort first with ascending sort
		// score 95.11 -> "004.89", score 10.00 -> "090.00"
		if score, ok := params["score"].(float64); ok {
			invertedScore := 100.0 - score
			return fmt.Sprintf("%06.2f", invertedScore)
		}
		return "100.00"
	case SortLevelCellCount:
		// Invert count so higher counts sort first with ascending sort
		// Uses 12-digit format to handle counts up to 999 billion
		// count 1000000 -> "999999999000" (inverted)
		maxCount := int64(999999999999)
		if count, ok := params["count"].(int64); ok {
			inverted := maxCount - count
			if inverted < 0 {
				inverted = 0
			}
			return fmt.Sprintf("%012d", inverted)
		}
		return "999999999999" // Low priority for missing counts
	case SortLevelInteractionScore:
		// Invert score so higher scores sort first with ascending sort
		// STRING scores are 0-1000, invert using 4-digit format
		// score 950 -> "0050", score 400 -> "0600"
		if score, ok := params["score"].(int); ok {
			inverted := 1000 - score
			return fmt.Sprintf("%04d", inverted)
		}
		return "1000" // Low priority for missing scores
	case SortLevelPublicationDate:
		// "YYYY-MM-DD" -> invert YYYYMMDD so the newest patent sorts first
		// (ascending lex). 2026-06-01 -> 79739398, 2007-01-01 -> 79929898.
		if dateStr, ok := params["date"].(string); ok {
			digits := strings.ReplaceAll(dateStr, "-", "")
			if len(digits) >= 8 {
				if ymd, err := strconv.Atoi(digits[:8]); err == nil && ymd > 0 {
					return fmt.Sprintf("%08d", 99999999-ymd)
				}
			}
		}
		return "99999999" // missing/invalid date sorts last
	case SortLevelDistance:
		// Genomic distance, ascending (NOT inverted): nearest neighbor first.
		// Zero-padded so lexical ascending order matches numeric ascending order.
		// Missing/negative/over-cap distances are clamped to the max so they sort last.
		dist := distanceSortMax
		if d, ok := params["distance"].(int64); ok && d >= 0 {
			dist = d
		}
		if dist > distanceSortMax {
			dist = distanceSortMax
		}
		return fmt.Sprintf("%0*d", distanceSortWidth, dist)
	default:
		return ""
	}
}

// addXrefWithSortLevels adds cross-reference with sort level values for ordering
// sortLevelValues: Pre-computed sort level values to append (e.g., ["01", "004.89"])
// These values are appended to both forward and reverse xref lines
// They will be stripped after sorting based on the count of sort levels
func (d *DataUpdate) addXrefWithSortLevels(key string, from string, value string, valueFrom string, sortLevelValues []string) {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	// Validate that target dataset has a valid ID
	if config.Dataconf[valueFrom]["id"] == "" {
		log.Printf("ERROR: Dataset '%s' has empty 'id' in config - cannot create xref from %s to %s", valueFrom, key, value)
		return
	}

	// Target datasets check
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)
	valueFromID := config.Dataconf[valueFrom]["id"]

	// Build base data lines
	dataLine := kup + tab + from + tab + vup + tab + valueFromID
	reverseDataLine := vup + tab + valueFromID + tab + kup + tab + from

	// Append sort level values
	for _, levelValue := range sortLevelValues {
		dataLine += tab + levelValue
		reverseDataLine += tab + levelValue
	}

	// Get source dataset name for directory naming
	sourceDatasetName := GetDatasetName(from)
	if sourceDatasetName == "" {
		sourceDatasetName = "unknown"
	}

	// Get target dataset name
	targetDatasetName := GetDatasetName(valueFromID)
	if targetDatasetName == "" {
		targetDatasetName = valueFrom
	}

	// Route through bucket system
	if !d.bucketPool.WriteForward(from, sourceDatasetName, kup, dataLine, targetDatasetName) {
		log.Printf("ERROR: addXrefWithSortLevels forward bucket write failed for dataset %s key %s", sourceDatasetName, kup)
	}
	if !d.bucketPool.WriteReverse(valueFromID, vup, reverseDataLine, sourceDatasetName) {
		log.Printf("ERROR: addXrefWithSortLevels reverse bucket write failed for target %s key %s", valueFrom, vup)
	}
}

// addXrefFull adds cross-reference with optional evidence code and relationship type
// evidence: Optional evidence/quality metadata (e.g., "TAS", "IEA" for Reactome)
// relationship: Optional relationship type (e.g., "Related pseudogene" for Entrez gene_group)
func (d *DataUpdate) addXrefFull(key string, from string, value string, valueFrom string, isLink bool, evidence string, relationship string) {

	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	evidence = strings.TrimSpace(evidence)
	relationship = strings.TrimSpace(relationship)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !isLink && !ok {
		//if config.Appconf["debug"] == "y" {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			//fmt.Println("Warn:Undefined xref name:", valueFrom, "with value", value, " skipped!. Define in data.json to be included")
			//not to print again.
			d.invalidXrefs.Set(valueFrom, "true")
		}
		//}
		return
	}

	// CRITICAL: Validate that target dataset has a valid ID
	// Empty valueFromID causes "Error while converting to int16" panic during generate phase
	if !isLink {
		if config.Dataconf[valueFrom]["id"] == "" {
			log.Printf("ERROR: Dataset '%s' has empty 'id' in config - cannot create xref from %s to %s", valueFrom, key, value)
			return
		}
	}

	// now target datasets check
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok && !isLink {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)

	// Storage format: KEY <tab> FROM <tab> VALUE <tab> DATASETID <tab> EVIDENCE <tab> RELATIONSHIP
	// Empty fields are stored as empty strings to maintain column positions
	dataLine := kup + tab + from + tab + vup + tab + config.Dataconf[valueFrom]["id"]
	if evidence != "" || relationship != "" {
		dataLine += tab + evidence
		if relationship != "" {
			dataLine += tab + relationship
		}
	}

	if isLink {
		// Skip keys that exceed LMDB max key size (prevents MDB_BAD_VALSIZE errors)
		if len(kup) > LMDBMaxKeySize {
			// Log first 100 chars of skipped key for debugging
			preview := kup
			if len(preview) > 100 {
				preview = preview[:100] + "..."
			}
			log.Printf("[TextSearch] Skipping long key (%d bytes > %d max) from %s: %s",
				len(kup), LMDBMaxKeySize, valueFrom, preview)
			return
		}
		// Text/keyword links route to textsearch buckets (alphabetic by first letter)
		// Use WriteReverse with from_{source} subdirectory for incremental update cleanup
		// Note: For isLink, 'from' is textLinkID ("0"), actual source is in valueFrom
		d.bucketPool.WriteReverse(TextSearchDatasetID, kup, dataLine, valueFrom)
	} else {
		// Reverse mapping also includes evidence and relationship
		valueFromID := config.Dataconf[valueFrom]["id"]
		reverseDataLine := vup + tab + valueFromID + tab + kup + tab + from
		if evidence != "" || relationship != "" {
			reverseDataLine += tab + evidence
			if relationship != "" {
				reverseDataLine += tab + relationship
			}
		}

		// Get source dataset name for directory naming
		sourceDatasetName := GetDatasetName(from)
		if sourceDatasetName == "" {
			sourceDatasetName = "unknown"
		}

		// Get target dataset name (canonical name from ID, not alias)
		targetDatasetName := GetDatasetName(valueFromID)
		if targetDatasetName == "" {
			targetDatasetName = valueFrom // fallback to alias if not found
		}

		// Add dummy sort values if source dataset has sorting configured
		// This ensures all forward and reverse xrefs have consistent field count
		dummySortValues := GetDummySortValues(sourceDatasetName)
		dataLine += dummySortValues
		reverseDataLine += dummySortValues

		// Route through bucket system (always available, auto-creates configs for all datasets)
		// Forward xref → {source}/forward/bucket_*.txt
		// Reverse xref → {target}/from_{source}/bucket_*.txt
		if !d.bucketPool.WriteForward(from, sourceDatasetName, kup, dataLine, targetDatasetName) {
			log.Printf("ERROR: addXrefFull forward bucket write failed for dataset %s key %s", sourceDatasetName, kup)
		}
		if !d.bucketPool.WriteReverse(valueFromID, vup, reverseDataLine, sourceDatasetName) {
			log.Printf("ERROR: addXrefFull reverse bucket write failed for target %s key %s", valueFrom, vup)
		}
	}

}

// =============================================================================
// MODEL SPECIES PRIORITY FOR SEARCH RESULT ORDERING
// =============================================================================
// When searching for gene symbols, model species (human, mouse, etc.) should
// appear first in results. This is achieved by adding a priority field during
// text link creation, sorting by key+priority, then stripping the priority field.

// modelSpeciesPriority maps taxonomy IDs to sort priority (lower = higher priority)
// These are the most commonly studied model organisms in biology research
var modelSpeciesPriority = map[string]string{
	"9606":  "01", // Human (Homo sapiens)
	"10090": "02", // Mouse (Mus musculus)
	"10116": "03", // Rat (Rattus norvegicus)
	"7955":  "04", // Zebrafish (Danio rerio)
	"7227":  "05", // Fruit fly (Drosophila melanogaster)
	"6239":  "06", // Nematode (Caenorhabditis elegans)
	"4932":  "07", // Yeast (Saccharomyces cerevisiae)
	"3702":  "08", // Arabidopsis (Arabidopsis thaliana)
}

// getModelSpeciesPriority returns the sort priority for a taxonomy ID
// Model species get low priority numbers (sorted first), others get "99" (sorted last)
func getModelSpeciesPriority(taxID string) string {
	if p, ok := modelSpeciesPriority[taxID]; ok {
		return p
	}
	return "99" // Non-model species sorted last
}

// addXrefWithPriority creates a text link with species priority for sorting
// The priority field is appended as field 7 and is stripped after sorting
// This ensures model species (human, mouse, etc.) appear first in search results
// Format: KEY <tab> FROM <tab> VALUE <tab> DATASETID <tab> EVIDENCE <tab> RELATIONSHIP <tab> PRIORITY
func (d *DataUpdate) addXrefWithPriority(key string, from string, value string, valueFrom string, isLink bool, taxID string) {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !isLink && !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	// CRITICAL: Validate that target dataset has a valid ID
	if !isLink {
		if config.Dataconf[valueFrom]["id"] == "" {
			log.Printf("ERROR: Dataset '%s' has empty 'id' in config - cannot create xref from %s to %s", valueFrom, key, value)
			return
		}
	}

	// Target dataset filtering
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok && !isLink {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)

	// Get priority based on taxonomy ID
	priority := getModelSpeciesPriority(taxID)

	// Storage format with priority: KEY <tab> FROM <tab> VALUE <tab> DATASETID <tab> <tab> <tab> PRIORITY
	// Empty evidence and relationship fields, priority at position 7
	dataLine := kup + tab + from + tab + vup + tab + config.Dataconf[valueFrom]["id"] + tab + tab + tab + priority

	if isLink {
		// Skip keys that exceed LMDB max key size
		if len(kup) > LMDBMaxKeySize {
			preview := kup
			if len(preview) > 100 {
				preview = preview[:100] + "..."
			}
			log.Printf("[TextSearch] Skipping long key (%d bytes > %d max) from %s: %s",
				len(kup), LMDBMaxKeySize, valueFrom, preview)
			return
		}
		// Text/keyword links route to textsearch buckets
		d.bucketPool.WriteReverse(TextSearchDatasetID, kup, dataLine, valueFrom)
	} else {
		// Non-link xrefs use standard addXrefFull (no priority needed for non-text-search)
		d.addXrefFull(key, from, value, valueFrom, isLink, "", "")
	}
}

// addTextLinkWithPriority creates a text link with a pre-computed priority string
// Used when callers need custom priority logic (e.g., combining species + xref count)
// priority: Pre-computed priority string for sorting (e.g., "01999900" for human with high xref count)
func (d *DataUpdate) addTextLinkWithPriority(key string, from string, value string, valueFrom string, priority string) {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)

	// Storage format with priority: KEY <tab> FROM <tab> VALUE <tab> DATASETID <tab> <tab> <tab> PRIORITY
	dataLine := kup + tab + from + tab + vup + tab + config.Dataconf[valueFrom]["id"] + tab + tab + tab + priority

	// Skip keys that exceed LMDB max key size
	if len(kup) > LMDBMaxKeySize {
		preview := kup
		if len(preview) > 100 {
			preview = preview[:100] + "..."
		}
		log.Printf("[TextSearch] Skipping long key (%d bytes > %d max) from %s: %s",
			len(kup), LMDBMaxKeySize, valueFrom, preview)
		return
	}
	// Text/keyword links route to textsearch buckets
	d.bucketPool.WriteReverse(TextSearchDatasetID, kup, dataLine, valueFrom)
}

// IntervalBinSize is the genomic bin width (2^14) for the point-in-interval
// index. An interval is indexed under a BIN:<chr>:<bin> keyword for every bin it
// spans, so a position query reaches overlapping intervals by computing
// bin(pos) and looking up that one keyword, then filtering by exact overlap.
const IntervalBinSize int64 = 16384

// IntervalBinPrefix namespaces interval-bin keywords inside the shared keyword
// index (users never type these, so there is no collision with text search).
const IntervalBinPrefix = "BIN:"

// NormalizeChr strips a leading "chr"/"Chr" so interval bins and variant keys
// (which use "1", "X", ... not "chr1") share one chromosome representation.
func NormalizeChr(chr string) string {
	if len(chr) > 3 && (chr[:3] == "chr" || chr[:3] == "Chr" || chr[:3] == "CHR") {
		return chr[3:]
	}
	return chr
}

// IntervalBinKey builds the keyword for a chromosome + bin number.
func IntervalBinKey(chr string, bin int64) string {
	return IntervalBinPrefix + NormalizeChr(chr) + ":" + strconv.FormatInt(bin, 10)
}

// addInterval indexes an interval entry [start,end] on chr so a point-in-interval
// query can retrieve it. It writes one keyword link per spanned bin, reusing the
// text-link (keyword) index. start/end are stored as-is on the entry; the bins
// are purely a reverse index into it.
func (d *DataUpdate) addInterval(id, dataset, chr string, start, end int64) {
	if id == "" || chr == "" || end < start || start < 0 {
		return
	}
	for b := start / IntervalBinSize; b <= end/IntervalBinSize; b++ {
		d.addXref(IntervalBinKey(chr, b), textLinkID, id, dataset, true)
	}
}

// this is similar with addXref but for only link datasets like orthologes,paralogs where no need text link checking and reverse mapping creation
func (d *DataUpdate) addXref2(key string, from string, value string, valueFrom string) {

	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	// CRITICAL: Validate that target dataset has a valid ID
	// Empty valueFromID causes "Error while converting to int16" panic during generate phase
	if config.Dataconf[valueFrom]["id"] == "" {
		log.Printf("ERROR: Dataset '%s' has empty 'id' in config - cannot create xref2 from %s to %s", valueFrom, key, value)
		return
	}

	// now target datasets check
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)
	valueFromID := config.Dataconf[valueFrom]["id"]
	line := kup + tab + from + tab + vup + tab + valueFromID

	// Get source dataset name for directory naming
	sourceDatasetName := GetDatasetName(from)
	if sourceDatasetName == "" {
		sourceDatasetName = "unknown"
	}

	// Get target dataset name (canonical name from ID, not alias)
	targetDatasetName := GetDatasetName(valueFromID)
	if targetDatasetName == "" {
		targetDatasetName = valueFrom // fallback to alias if not found
	}

	// Add dummy sort values if source dataset has sorting configured
	line += GetDummySortValues(sourceDatasetName)

	// Route through bucket system (always available, auto-creates configs for all datasets)
	// Link datasets only have forward xrefs (no reverse mapping)
	// Try source dataset first, then target dataset as fallback
	if !d.bucketPool.WriteForward(from, sourceDatasetName, kup, line, targetDatasetName) {
		if !d.bucketPool.WriteForward(valueFromID, targetDatasetName, vup, line, targetDatasetName) {
			log.Printf("ERROR: addXref2 bucket write failed for both source %s and target %s", sourceDatasetName, targetDatasetName)
		}
	}
}

// addXref2Bucketed routes link dataset xrefs through bucket system
// For link datasets (taxchild, taxparent, gochild, goparent, etc.), the key is from
// the parent dataset (taxonomy, go, etc.) which has bucket config.
// bucketDatasetID: the dataset ID to use for bucket routing (e.g., taxonomy's ID for taxchild/taxparent)
func (d *DataUpdate) addXref2Bucketed(key string, from string, value string, valueFrom string, bucketDatasetID string) {

	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	// CRITICAL: Validate that target dataset has a valid ID
	// Empty valueFromID causes "Error while converting to int16" panic during generate phase
	if config.Dataconf[valueFrom]["id"] == "" {
		log.Printf("ERROR: Dataset '%s' has empty 'id' in config - cannot create xref2Bucketed from %s to %s", valueFrom, key, value)
		return
	}

	// Target datasets check
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)
	valueFromID := config.Dataconf[valueFrom]["id"]

	line := kup + tab + from + tab + vup + tab + valueFromID

	// Get dataset name for directory naming
	bucketDatasetName := GetDatasetName(bucketDatasetID)
	if bucketDatasetName == "" {
		bucketDatasetName = "unknown"
	}

	// Get target dataset name (canonical name from ID, not alias)
	targetDatasetName := GetDatasetName(valueFromID)
	if targetDatasetName == "" {
		targetDatasetName = valueFrom // fallback to alias if not found
	}

	// Add dummy sort values if bucket dataset has sorting configured
	line += GetDummySortValues(bucketDatasetName)

	// Route through bucket pool using the specified bucket dataset
	// This allows link datasets (taxchild, taxparent) to use parent dataset's buckets
	d.bucketPool.WriteForward(bucketDatasetID, bucketDatasetName, kup, line, targetDatasetName)
	_ = vup // Suppress unused warning (not needed for link datasets)
}

// addXrefBucketed routes xrefs through bucket system for optimized datasets
// All datasets are routed through the bucket system with alphabetic fallback
func (d *DataUpdate) addXrefBucketed(key, from, value, valueFrom string, isLink bool) {

	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !isLink && !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	// Target datasets check
	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok && !isLink {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)

	valueFromID := config.Dataconf[valueFrom]["id"]

	// Build forward and reverse lines (same format as addXref)
	forwardLine := kup + tab + from + tab + vup + tab + valueFromID
	reverseLine := vup + tab + valueFromID + tab + kup + tab + from

	// Get source dataset name for directory naming
	sourceDatasetName := GetDatasetName(from)
	if sourceDatasetName == "" {
		sourceDatasetName = "unknown"
	}

	// Get target dataset name (canonical name from ID, not alias)
	targetDatasetName := GetDatasetName(valueFromID)
	if targetDatasetName == "" {
		targetDatasetName = valueFrom // fallback to alias if not found
	}

	// Add dummy sort values if source dataset has sorting configured
	dummySortValues := GetDummySortValues(sourceDatasetName)
	forwardLine += dummySortValues
	reverseLine += dummySortValues

	// Route through source-tagged bucket directories
	// Forward xref → {source}/forward/bucket_*.txt
	d.bucketPool.WriteForward(from, sourceDatasetName, kup, forwardLine, targetDatasetName)
	// Reverse xref → {target}/from_{source}/bucket_*.txt
	d.bucketPool.WriteReverse(valueFromID, vup, reverseLine, sourceDatasetName)

	// Text search link (routes through textsearch buckets)
	// Skip keys that exceed LMDB max key size (prevents MDB_BAD_VALSIZE errors)
	if isLink {
		if len(kup) > LMDBMaxKeySize {
			// Log first 100 chars of skipped key for debugging
			preview := kup
			if len(preview) > 100 {
				preview = preview[:100] + "..."
			}
			log.Printf("[TextSearch] Skipping long key (%d bytes > %d max) from %s: %s",
				len(kup), LMDBMaxKeySize, from, preview)
		} else {
			textLine := kup + tab + textLinkID + tab + vup + tab + from
			// Use WriteReverse with from_{source} subdirectory for incremental update cleanup
			d.bucketPool.WriteReverse(TextSearchDatasetID, kup, textLine, sourceDatasetName)
		}
	}
}

// addXrefBucketedWithEvidence is addXrefBucketed plus an evidence code attached to
// the edge (field index 4, matching addXrefFull's layout and mergeg's line[4] read,
// surfaced as Xref.evidence). Used to attach a GO annotation's ECO code to the
// uniprot->go edge so evidence is per-annotation, not just an entry-level uniprot->eco edge.
func (d *DataUpdate) addXrefBucketedWithEvidence(key, from, value, valueFrom string, isLink bool, evidence string) {

	if evidence == "" {
		d.addXrefBucketed(key, from, value, valueFrom, isLink)
		return
	}

	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	if len(key) == 0 || len(value) == 0 || len(from) == 0 {
		return
	}

	if _, ok := config.Dataconf[valueFrom]; !isLink && !ok {
		if val, _ := d.invalidXrefs.Get(valueFrom); val == nil {
			d.invalidXrefs.Set(valueFrom, "true")
		}
		return
	}

	if _, ok := d.targetDatasets[valueFrom]; d.hasTargets && !ok && !isLink {
		return
	}

	kup := strings.ToUpper(key)
	vup := strings.ToUpper(value)

	valueFromID := config.Dataconf[valueFrom]["id"]

	// Same layout as addXrefBucketed but with evidence as field index 4
	// (KEY FROM VALUE DATASETID EVIDENCE), before any dummy sort values.
	forwardLine := kup + tab + from + tab + vup + tab + valueFromID + tab + evidence
	reverseLine := vup + tab + valueFromID + tab + kup + tab + from + tab + evidence

	sourceDatasetName := GetDatasetName(from)
	if sourceDatasetName == "" {
		sourceDatasetName = "unknown"
	}
	targetDatasetName := GetDatasetName(valueFromID)
	if targetDatasetName == "" {
		targetDatasetName = valueFrom
	}

	dummySortValues := GetDummySortValues(sourceDatasetName)
	forwardLine += dummySortValues
	reverseLine += dummySortValues

	d.bucketPool.WriteForward(from, sourceDatasetName, kup, forwardLine, targetDatasetName)
	d.bucketPool.WriteReverse(valueFromID, vup, reverseLine, sourceDatasetName)
}

// addProp3Bucketed routes properties through bucket system
// Uses source-tagged directory structure for incremental updates
func (d *DataUpdate) addProp3Bucketed(key, from string, attr []byte) {

	key = strings.TrimSpace(key)

	if len(key) == 0 || len(from) == 0 || len(attr) <= 2 { // empty attr {}
		return
	}

	// Get dataset name for directory naming
	datasetName := GetDatasetName(from)
	if datasetName == "" {
		datasetName = "unknown"
	}

	kup := strings.ToUpper(key)

	// Panic on keys that exceed LMDB max key size - fix the data source instead of silently skipping
	if len(kup) > LMDBMaxKeySize {
		preview := kup
		if len(preview) > 200 {
			preview = preview[:200] + "..."
		}
		panic(fmt.Sprintf("addProp3Bucketed: key too long (%d > %d bytes) - fix data source! from=%s key=%s",
			len(kup), LMDBMaxKeySize, from, preview))
	}

	line := kup + tab + from + tab + string(attr) + tab + textStoreID

	// Add dummy sort values only for datasets with sorting configured
	line += GetDummySortValues(datasetName)

	d.bucketPool.WriteForward(from, datasetName, kup, line, "entry")
}

// addXrefViaKeyword resolves keyword to database identifiers via lookup, then creates xrefs
// keyword: The keyword to lookup (e.g., "BRCA1")
// keywordDataset: Dataset to filter results (empty string = accept all matches for auto-enrichment)
// targetValue: The value to link to (e.g., HPO ID)
// targetDataset: The dataset of the target value
// from: Source dataset name
// isLink: Whether this is a link-only relationship
func (d *DataUpdate) addXrefViaKeyword(keyword string, keywordDataset string, targetValue string, targetDataset string, from string, isLink bool) {
	if d.lookupService == nil {
		return
	}

	// Lookup keyword in database
	result, err := d.lookup(keyword)
	if err != nil || result == nil || len(result.Results) == 0 {
		return
	}

	//fmt.Println("=== Lookup result for keyword:", keyword, "===")
	//fmt.Println("Total results:", len(result.Results))
	//for i, r := range result.Results {
	//	fmt.Printf("Result[%d]: Identifier=%s, Dataset=%d, IsLink=%v, Entries count=%d\n",
	//		i, r.Identifier, r.Dataset, r.IsLink, len(r.Entries))
	//}
	//fmt.Println("==========================================")

	// Resolve the filter dataset id once (when a specific keywordDataset is requested).
	var filterID uint32
	hasFilter := false
	if keywordDataset != "" {
		if idStr, ok := config.Dataconf[keywordDataset]["id"]; ok {
			fmt.Sscanf(idStr, "%d", &filterID)
			hasFilter = true
		}
	}
	keywordLower := strings.ToLower(strings.TrimSpace(keyword))
	keywordKey := strings.ToUpper(keywordLower) // stored keys are uppercased

	// processEntry filters, guards, and creates the xref for one looked-up entry.
	// Shared by the root-page entries and the continuation-page entries below.
	// The same entry can appear in both the root page and a continuation page;
	// dedupe so the forward bucket does not carry duplicate edges.
	added := make(map[string]bool)
	processEntry := func(entry *pbuf.XrefEntry) {
		if hasFilter && entry.Dataset != filterID {
			return
		}
		resolvedDatasetName, ok := config.DataconfIDIntToString[entry.Dataset]
		if !ok {
			return
		}
		// Tokenized ontology targets (efo/bao/cl/mondo/...) index every
		// significant word of each name/synonym, so a keyword can match a term
		// that merely mentions the word. Require an exact name/synonym match for
		// those. Non-ontology targets (mesh/ensembl/hgnc, full-name indexed)
		// return no names here and pass through unchanged.
		if names := d.ontologyTermNames(entry.Identifier, entry.Dataset); len(names) > 0 {
			if !names[keywordLower] {
				return
			}
		}
		// HGNC text search is alias-broad: "AR" matches four genes, "MET"
		// three. For gene-symbol datasets such as MSigDB we want one gene per
		// official symbol, not every alias hit (which inflates set members and
		// can make overlap exceed the set size).
		if keywordDataset == "hgnc" && hasFilter {
			full, ferr := d.lookupFullEntry(entry.Identifier, filterID)
			if ferr != nil || full == nil {
				return
			}
			a := full.GetHgnc()
			if a == nil {
				return
			}
			exact := false
			for _, candidate := range a.Symbols {
				if strings.EqualFold(candidate, keyword) {
					exact = true
					break
				}
			}
			if !exact {
				return
			}
		}
		xrefTargetDataset := keywordDataset
		if xrefTargetDataset == "" {
			xrefTargetDataset = resolvedDatasetName
		}
		// Create xref FROM the source (targetValue/targetDataset) TO the entry.
		key := strconv.FormatUint(uint64(entry.Dataset), 10) + ":" + entry.Identifier
		if added[key] {
			return
		}
		added[key] = true
		d.addXref(targetValue, from, entry.Identifier, xrefTargetDataset, isLink)
	}

	// When lookup returns a keyword result, the actual identifiers are in the entries.
	for _, r := range result.Results {
		if !r.IsLink {
			continue
		}
		// Root-page entries.
		for _, entry := range r.Entries {
			processEntry(entry)
		}
		// Follow continuation pages so high-cardinality keywords (e.g. "EGFR",
		// ~1.5K entries across many pages) don't drop a target that sits beyond
		// the root page — addXref via Lookup otherwise only sees the root.
		// Scoped to the requested dataset's pages (DatasetPages carries the page
		// list per dataset), so this stays cheap; keywordDataset=="" stays
		// root-only (no single target dataset to page through).
		if hasFilter && len(r.DatasetPages) > 0 {
			if pageInfo, ok := r.DatasetPages[filterID]; ok {
				for _, page := range pageInfo.Pages {
					pageKey := keywordKey + pageKeySep + config.DataconfIDToPageKey[0] + page
					xrefPage, perr := d.lookupPage(pageKey, filterID)
					if (perr != nil || xrefPage == nil) && filterID != 0 {
						// pages may be stored under the main (0) federation
						xrefPage, perr = d.lookupPage(pageKey, 0)
					}
					if perr != nil || xrefPage == nil {
						continue
					}
					for _, entry := range xrefPage.Entries {
						processEntry(entry)
					}
				}
			}
		}
	}
}

// =============================================================================
// HUMAN GENE CROSS-REFERENCE FUNCTIONS
// =============================================================================
// These functions create cross-references from source entities to human gene databases.
// Use addHumanGeneXrefsAll for comprehensive coverage (recommended).
// Individual functions available for specific use cases.
//
// Coverage comparison:
// - HGNC:    ~43K official human gene symbols (no LOC/predicted genes)
// - Entrez:  ~60K+ human genes (includes LOC identifiers, predicted genes)
// - Ensembl: ~40K+ human genes (includes genomic coordinates, transcripts)
// =============================================================================

// addHumanGeneXrefsViaHGNC creates cross-reference to HGNC via gene symbol lookup
// Uses HGNC which only contains official human gene symbols (~43K genes)
// Does NOT include LOC identifiers or predicted genes
// Creates: sourceID → HGNC (human only by definition)
func (d *DataUpdate) addHumanGeneXrefsViaHGNC(geneSymbol, sourceID, sourceDatasetID string) {
	if d.lookupService == nil {
		return
	}

	hgncDatasetID, ok := config.Dataconf["hgnc"]["id"]
	if !ok {
		return
	}

	var hgncDatasetInt uint32
	fmt.Sscanf(hgncDatasetID, "%d", &hgncDatasetInt)

	hgncEntry, err := d.lookupInDataset(geneSymbol, hgncDatasetInt)
	if err != nil || hgncEntry == nil {
		d.geneXrefStats.Lock()
		d.geneXrefStats.hgncNotFound++
		d.geneXrefStats.Unlock()
		return
	}

	d.geneXrefStats.Lock()
	d.geneXrefStats.hgncFound++
	d.geneXrefStats.Unlock()
	d.addXref(sourceID, sourceDatasetID, hgncEntry.Identifier, "hgnc", false)
}

// addHumanGeneXrefsViaEntrez creates cross-reference to Entrez via gene symbol lookup
// Uses Entrez for comprehensive coverage (includes all LOC identifiers, predicted genes)
// Filters to only human genes (has taxonomy 9606 cross-reference)
// Creates: sourceID → Entrez (human only)
func (d *DataUpdate) addHumanGeneXrefsViaEntrez(geneSymbol, sourceID, sourceDatasetID string) {
	if d.lookupService == nil {
		return
	}

	entrezDatasetID, ok := config.Dataconf["entrez"]["id"]
	if !ok {
		return
	}
	taxDatasetID, ok := config.Dataconf["taxonomy"]["id"]
	if !ok {
		return
	}

	var entrezDatasetInt, taxDatasetInt uint32
	fmt.Sscanf(entrezDatasetID, "%d", &entrezDatasetInt)
	fmt.Sscanf(taxDatasetID, "%d", &taxDatasetInt)

	// Use lookupHumanEntrezGene which iterates through ALL matches to find human
	entrezEntry, err := d.lookupHumanEntrezGene(geneSymbol, entrezDatasetInt, taxDatasetInt)
	if err != nil {
		log.Printf("[Entrez xref] Error looking up %s: %v", geneSymbol, err)
		d.geneXrefStats.Lock()
		d.geneXrefStats.entrezNotFound++
		d.geneXrefStats.Unlock()
		return
	}
	if entrezEntry == nil {
		log.Printf("[Entrez xref] No entry found for %s", geneSymbol)
		d.geneXrefStats.Lock()
		d.geneXrefStats.entrezNotFound++
		d.geneXrefStats.Unlock()
		return
	}

	d.geneXrefStats.Lock()
	d.geneXrefStats.entrezFound++
	d.geneXrefStats.Unlock()
	d.addXref(sourceID, sourceDatasetID, entrezEntry.Identifier, "entrez", false)
}

// addHumanGeneXrefsViaEnsembl creates cross-reference to Ensembl via gene symbol lookup
// Uses Ensembl human genes (genome="homo_sapiens")
// Provides access to genomic coordinates, transcripts, and Ensembl-specific data
// Creates: sourceID → Ensembl (human only)
func (d *DataUpdate) addHumanGeneXrefsViaEnsembl(geneSymbol, sourceID, sourceDatasetID string) {
	if d.lookupService == nil {
		return
	}

	ensemblDatasetID, ok := config.Dataconf["ensembl"]["id"]
	if !ok {
		return
	}

	var ensemblDatasetInt uint32
	fmt.Sscanf(ensemblDatasetID, "%d", &ensemblDatasetInt)

	// Use lookupHumanEnsemblGene which iterates through ALL matches to find human
	ensemblEntry, err := d.lookupHumanEnsemblGene(geneSymbol, ensemblDatasetInt)
	if err != nil || ensemblEntry == nil {
		d.geneXrefStats.Lock()
		d.geneXrefStats.ensemblNotFound++
		d.geneXrefStats.Unlock()
		return
	}

	d.geneXrefStats.Lock()
	d.geneXrefStats.ensemblFound++
	d.geneXrefStats.Unlock()
	d.addXref(sourceID, sourceDatasetID, ensemblEntry.Identifier, "ensembl", false)
}

// addHumanGeneXrefsAll creates cross-references to ALL gene databases: HGNC, Entrez, and Ensembl
// This ensures all query paths work: >>hgnc>>dataset, >>entrez>>dataset, >>ensembl>>dataset
//
// LOOKUP STRATEGY (Two-Phase Approach):
// Each lookup (Entrez, Ensembl) uses a two-phase strategy:
//
//	Phase 1: Direct text search with species filter
//	         - Entrez:  >>entrez[entrez.tax_id=="9606"]
//	         - Ensembl: >>ensembl[ensembl.genome=="homo_sapiens"]
//	Phase 2: If Phase 1 fails, try via HGNC (no filter needed, HGNC is human-only)
//	         - Entrez:  >>hgnc>>entrez
//	         - Ensembl: >>hgnc>>ensembl
//
// WHY TWO PHASES?
//   - Phase 1 handles genes that exist directly in the target database with their symbol
//     (e.g., LOC genes in Entrez, standard genes in Ensembl)
//   - Phase 2 handles genes with naming convention differences where HGNC provides
//     the canonical mapping (e.g., MT-RNR2 -> HGNC:7471 -> entrez:4550)
//
// DATABASE COVERAGE COMPARISON (HGNC vs Entrez vs Ensembl):
//
// HGNC (HUGO Gene Nomenclature Committee):
//   - Human-only database (~43,000 approved gene symbols)
//   - Provides official, standardized gene symbols and names
//   - Best for: Canonical gene symbol resolution, synonym mapping
//   - Coverage: Protein-coding genes, RNA genes, pseudogenes with approved symbols
//   - NOT covered: LOC genes, many provisional/unapproved gene annotations
//
// Entrez Gene (NCBI):
//   - Multi-species database (~65 million genes across all species)
//   - Human subset: ~65,000 genes including provisional annotations
//   - Best for: Comprehensive coverage, LOC genes, recent annotations
//   - Coverage: All annotated genes including provisional (LOC) IDs
//   - Unique: LOC genes (e.g., LOC121852934) - NCBI provisional IDs
//   - Naming: May use different symbols than HGNC (e.g., RNR2 vs MT-RNR2)
//
// Ensembl:
//   - Multi-species database with focus on genome annotation
//   - Human subset: ~60,000 genes (ENSG IDs)
//   - Best for: Genome coordinates, transcripts, regulatory features
//   - Coverage: Genes mapped to reference genome assembly
//   - NOT covered: Many LOC genes, some provisional annotations
//   - Naming: Uses HGNC symbols when available
//
// EXPECTED LOOKUP RESULTS BY GENE TYPE:
//
// ┌─────────────────────────┬────────┬────────┬─────────┐
// │ Gene Type               │ HGNC   │ Entrez │ Ensembl │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Standard genes          │ ✓      │ ✓      │ ✓       │
// │ (BRCA1, TP53, EGFR)     │        │        │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ LOC genes               │ ✗      │ ✓      │ ✗       │
// │ (LOC121852934)          │        │        │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Non-coding RNA genes    │ ✓      │ ✗      │ ✓       │
// │ (Y_RNA, SNORA, SNORD)   │        │        │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Mitochondrial genes     │ ✓      │ ✓*     │ ✓       │
// │ (MT-RNR2, MT-ND1)       │        │ *via   │         │
// │                         │        │ HGNC   │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Immunoglobulin loci     │ ✓      │ ✓      │ ✗       │
// │ (IGH, IGK, IGL)         │        │        │ complex │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ tRNA genes              │ varies │ varies │ varies  │
// │ (TRH-GTG2-1)            │        │        │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Endogenous retroviruses │ varies │ ✓      │ varies  │
// │ (ERVK-19, ERVFRD-2)     │        │        │         │
// ├─────────────────────────┼────────┼────────┼─────────┤
// │ Locus control regions   │ ✓      │ ✓      │ ✗       │
// │ (H19-ICR, HBA-LCR)      │        │        │ not gene│
// └─────────────────────────┴────────┴────────┴─────────┘
//
// NOTES:
// - ✓ = Usually found, ✗ = Usually not found
// - "varies" = Coverage depends on specific gene
// - *via HGNC = Direct lookup may fail, but HGNC fallback succeeds
// - LOC genes are the most common "not found" case for Ensembl lookups
// - Non-coding RNA genes (Y_RNA, snoRNAs) often in HGNC/Ensembl but not Entrez
//
// PARAMETERS:
//
//	geneSymbol: Gene symbol (e.g., "BRCA1", "TP53", "LOC124900163", "MT-RNR2")
//	sourceID: The source entity identifier (e.g., variant ID, disease ID)
//	sourceDatasetID: The dataset ID of the source entity
func (d *DataUpdate) addHumanGeneXrefsAll(geneSymbol, sourceID, sourceDatasetID string) {
	d.addHumanGeneXrefsViaHGNC(geneSymbol, sourceID, sourceDatasetID)
	d.addHumanGeneXrefsViaEntrez(geneSymbol, sourceID, sourceDatasetID)
	d.addHumanGeneXrefsViaEnsembl(geneSymbol, sourceID, sourceDatasetID)
	d.maybeLogGeneXrefStats()
}

// addHumanGeneXrefsViaEnsg cross-references a source entity to HGNC and Entrez by
// resolving from an EXACT Ensembl gene id (ENSG) via the ensembl→hgnc / ensembl→entrez
// mappings, rather than by gene symbol. Symbol lookup is alias-prone: e.g. "NME1" is a
// former alias of the unrelated gene RMRP, so a symbol lookup can staple one gene's data
// onto a neighbour (and a gene absent from the target namespace can mis-resolve to a
// neighbour instead of returning nothing). Anchoring on the ENSG is exact and
// alias-immune. Use this when the source record carries a reliable ENSG (e.g.
// gnomad_constraint); the caller should link Ensembl directly since the ENSG is known.
func (d *DataUpdate) addHumanGeneXrefsViaEnsg(ensgID, sourceID, sourceDatasetID string) {
	if d.lookupService == nil {
		return
	}
	d.addXrefViaEnsgMap(ensgID, sourceID, sourceDatasetID, ">>ensembl>>hgnc", "hgnc")
	d.addXrefViaEnsgMap(ensgID, sourceID, sourceDatasetID, ">>ensembl>>entrez", "entrez")
}

// addXrefViaEnsgMap resolves ensgID through a map query and adds the first target as an
// xref in targetDataset. When the mapping yields nothing it is a no-op — a gene absent
// from the target namespace correctly gets no edge (rather than a wrong neighbour's).
func (d *DataUpdate) addXrefViaEnsgMap(ensgID, sourceID, sourceDatasetID, query, targetDataset string) {
	result, err := d.lookupService.MapFilterLite([]string{ensgID}, query, "")
	if err != nil || result == nil {
		return
	}
	for _, mapping := range result.Mappings {
		if len(mapping.Targets) > 0 {
			id := extractIDFromLiteTarget(mapping.Targets[0])
			if id != "" {
				d.addXref(sourceID, sourceDatasetID, id, targetDataset, false)
				return
			}
		}
	}
}

// maybeLogGeneXrefStats logs gene xref statistics every 100K lookups
func (d *DataUpdate) maybeLogGeneXrefStats() {
	d.geneXrefStats.Lock()
	entrezTotal := d.geneXrefStats.entrezFound + d.geneXrefStats.entrezNotFound + d.geneXrefStats.entrezNotHuman
	total := d.geneXrefStats.hgncFound + d.geneXrefStats.hgncNotFound +
		entrezTotal + d.geneXrefStats.ensemblFound + d.geneXrefStats.ensemblNotFound

	// Log every 300K lookups (100K calls to addHumanGeneXrefsAll = 300K individual lookups)
	if total-d.geneXrefStats.lastLogCount >= 300000 {
		d.geneXrefStats.lastLogCount = total
		log.Printf("Gene xref stats: HGNC %d/%d, Entrez %d/%d (notHuman:%d), Ensembl %d/%d",
			d.geneXrefStats.hgncFound, d.geneXrefStats.hgncFound+d.geneXrefStats.hgncNotFound,
			d.geneXrefStats.entrezFound, entrezTotal, d.geneXrefStats.entrezNotHuman,
			d.geneXrefStats.ensemblFound, d.geneXrefStats.ensemblFound+d.geneXrefStats.ensemblNotFound)
	}
	d.geneXrefStats.Unlock()
}

// LogGeneXrefStatsFinal logs final gene xref statistics (call at end of processing)
func (d *DataUpdate) LogGeneXrefStatsFinal() {
	if d.geneXrefStats == nil {
		return
	}
	d.geneXrefStats.Lock()
	defer d.geneXrefStats.Unlock()

	hgncTotal := d.geneXrefStats.hgncFound + d.geneXrefStats.hgncNotFound
	entrezTotal := d.geneXrefStats.entrezFound + d.geneXrefStats.entrezNotFound + d.geneXrefStats.entrezNotHuman
	ensemblTotal := d.geneXrefStats.ensemblFound + d.geneXrefStats.ensemblNotFound

	if hgncTotal+entrezTotal+ensemblTotal == 0 {
		return
	}

	log.Printf("=== Gene Xref Final Summary ===")
	log.Printf("HGNC:    %d found / %d total (%.1f%% success)",
		d.geneXrefStats.hgncFound, hgncTotal,
		float64(d.geneXrefStats.hgncFound)*100/float64(hgncTotal+1))
	log.Printf("Entrez:  %d found / %d total (%.1f%% success) [%d not found, %d failed human check]",
		d.geneXrefStats.entrezFound, entrezTotal,
		float64(d.geneXrefStats.entrezFound)*100/float64(entrezTotal+1),
		d.geneXrefStats.entrezNotFound, d.geneXrefStats.entrezNotHuman)
	log.Printf("Ensembl: %d found / %d total (%.1f%% success)",
		d.geneXrefStats.ensemblFound, ensemblTotal,
		float64(d.geneXrefStats.ensemblFound)*100/float64(ensemblTotal+1))
}

// isHumanGene checks if an Entrez gene is human by looking for taxonomy 9606 cross-reference
func (d *DataUpdate) isHumanGene(entrezID string, entrezDatasetInt uint32) bool {
	taxDatasetID, ok := config.Dataconf["taxonomy"]["id"]
	if !ok {
		return false
	}

	var taxDatasetInt uint32
	fmt.Sscanf(taxDatasetID, "%d", &taxDatasetInt)

	fullEntry, err := d.lookupFullEntry(entrezID, entrezDatasetInt)
	if err != nil || fullEntry == nil {
		return false
	}

	// Check inline entries for taxonomy 9606
	for _, entry := range fullEntry.Entries {
		if entry.Dataset == taxDatasetInt && entry.Identifier == "9606" {
			return true
		}
	}

	// Check paginated entries if taxonomy is in pages
	// Page key format: rootKey + \x00 + datasetKey(2 chars) + pageIndex
	if pageInfo, ok := fullEntry.DatasetPages[taxDatasetInt]; ok {
		for _, page := range pageInfo.Pages {
			pageKey := entrezID + pageKeySep + config.DataconfIDToPageKey[entrezDatasetInt] + page
			pageResult, err := d.lookupPage(pageKey, entrezDatasetInt)
			if err != nil || pageResult == nil {
				continue
			}
			for _, entry := range pageResult.Entries {
				if entry.Dataset == taxDatasetInt && entry.Identifier == "9606" {
					return true
				}
			}
		}
	}

	return false
}

// resolveEntrezEntry looks up an Entrez Gene ID and returns its Xref entry
// (carrying that gene's cross-references), or nil if the lookup service is
// unavailable, the dataset is not configured, or the gene is not found.
func (d *DataUpdate) resolveEntrezEntry(entrezGeneID string) *pbuf.Xref {
	if d.lookupService == nil {
		return nil
	}

	entrezDatasetID, ok := config.Dataconf["entrez"]["id"]
	if !ok {
		return nil // Entrez dataset not configured
	}

	var entrezDatasetInt uint32
	fmt.Sscanf(entrezDatasetID, "%d", &entrezDatasetInt)

	result, err := d.lookup(entrezGeneID)
	if err != nil || result == nil || len(result.Results) == 0 {
		return nil // Entrez Gene ID not found in database
	}

	for _, xref := range result.Results {
		if xref.Dataset == entrezDatasetInt {
			return xref
		}
	}
	return nil
}

// addXrefEnsemblViaEntrez creates a cross-reference to Ensembl gene via Entrez Gene ID
// entrezGeneID: NCBI Gene ID (Entrez Gene ID) as string
// sourceID: The identifier of the source entity (e.g., activity ID, bioassay ID)
// sourceDatasetID: The dataset ID of the source entity
func (d *DataUpdate) addXrefEnsemblViaEntrez(entrezGeneID, sourceID, sourceDatasetID string) {
	entrezEntry := d.resolveEntrezEntry(entrezGeneID)
	if entrezEntry == nil || len(entrezEntry.Entries) == 0 {
		return // No Entrez entry found or no cross-references
	}

	ensemblDatasetID, ok := config.Dataconf["ensembl"]["id"]
	if !ok {
		return
	}

	var ensemblDatasetInt uint32
	fmt.Sscanf(ensemblDatasetID, "%d", &ensemblDatasetInt)

	// Look for Ensembl gene in Entrez entry's cross-references
	for _, entry := range entrezEntry.Entries {
		if entry.Dataset == ensemblDatasetInt {
			// Found Ensembl gene - create cross-reference
			d.addXref(sourceID, sourceDatasetID, entry.Identifier, "ensembl", false)
			return // Only need one Ensembl reference
		}
	}
}

// addXrefEnsemblUniProtViaEntrez creates Ensembl gene AND UniProt cross-references
// for a source entry via a single Entrez Gene lookup.
//
// Some sources (e.g. PubChem BioAssay/BioActivity) carry only an NCBI Gene ID, and
// their protein-accession column is sparsely populated — so the direct source->uniprot
// edge is missing for many well-studied targets (e.g. KRAS: gene 3845 -> P01116).
// The curated Entrez entry already links the gene to its protein products (UniProt's
// `DR GeneID` lines produce the reverse entrez->uniprot edge), so we derive the protein
// link from the same lookup that resolves Ensembl. This reuses the existing lookup call,
// adding no extra cost over addXrefEnsemblViaEntrez.
func (d *DataUpdate) addXrefEnsemblUniProtViaEntrez(entrezGeneID, sourceID, sourceDatasetID string) {
	entrezEntry := d.resolveEntrezEntry(entrezGeneID)
	if entrezEntry == nil || len(entrezEntry.Entries) == 0 {
		return // No Entrez entry found or no cross-references
	}

	ensemblDatasetID, ensOk := config.Dataconf["ensembl"]["id"]
	uniprotDatasetID, uniOk := config.Dataconf["uniprot"]["id"]

	var ensemblDatasetInt, uniprotDatasetInt uint32
	if ensOk {
		fmt.Sscanf(ensemblDatasetID, "%d", &ensemblDatasetInt)
	}
	if uniOk {
		fmt.Sscanf(uniprotDatasetID, "%d", &uniprotDatasetInt)
	}

	ensemblDone := false
	for _, entry := range entrezEntry.Entries {
		if ensOk && !ensemblDone && entry.Dataset == ensemblDatasetInt {
			// One Ensembl gene reference is enough.
			d.addXref(sourceID, sourceDatasetID, entry.Identifier, "ensembl", false)
			ensemblDone = true
		} else if uniOk && entry.Dataset == uniprotDatasetInt {
			// A gene can have multiple curated protein products; link each.
			d.addXref(sourceID, sourceDatasetID, entry.Identifier, "uniprot", false)
		}
	}
}

func (d *DataUpdate) selectEnsembls() map[string]ensembl {

	selectedEnsembls := []string{}
	for _, src := range allEnsembls { // this is to check command line ensembl datasets if yes genome selection will be only within those ones otherwise all
		if _, ok := d.inDatasets[src]; ok {
			selectedEnsembls = append(selectedEnsembls, src)
		}
	}

	// Only process ensembl if explicitly included in datasets (-d parameter)
	if len(selectedEnsembls) == 0 {
		return map[string]ensembl{}
	}

	ensembls := map[string]ensembl{}

	for _, src := range selectedEnsembls {
		switch src {
		case "ensembl":
			ensembls["ensembl"] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_ENSEMBL, ftpAddress: config.Appconf["ensembl_ftp"]}
		case "ensembl_bacteria":
			ensembls[src] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_BACTERIA, ftpAddress: config.Appconf["ensembl_genomes_ftp"]}
		case "ensembl_fungi":
			ensembls[src] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_FUNGI, ftpAddress: config.Appconf["ensembl_genomes_ftp"]}
		case "ensembl_metazoa":
			ensembls[src] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_METAZOA, ftpAddress: config.Appconf["ensembl_genomes_ftp"]}
		case "ensembl_plants":
			ensembls[src] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_PLANT, ftpAddress: config.Appconf["ensembl_genomes_ftp"]}
		case "ensembl_protists":
			ensembls[src] = ensembl{source: src, d: d, branch: pbuf.Ensemblbranch_PROTIST, ftpAddress: config.Appconf["ensembl_genomes_ftp"]}
		}
	}

	// select genomes
	res := map[string]ensembl{}
	for src, ens := range ensembls {

		if ens.selectGenomes() {
			res[src] = ens
		}

	}

	return res
}

func check(err error) {

	if err != nil {
		log.Fatal("Error: ", err)
	}

}

// checkWithContext provides error context with dataset and operation information
func checkWithContext(err error, dataset string, operation string) {
	if err != nil {
		log.Fatalf("[%s] Error during %s: %v", dataset, operation, err)
	}
}

// initLookupDB initializes the lookup service for keyword-to-ID resolution
func (d *DataUpdate) initLookupDB() {
	// Check if lookup database is disabled via --lookupdb flag
	if !d.useLookupDB {
		log.Println("Lookup database disabled (use --lookupdb flag to enable)")
		return
	}

	lookupDbDir, ok := config.Appconf["lookupDbDir"]
	if !ok {
		return
	}

	// The lookup database is only ever read. Attach it strictly read-only so
	// it is safe to point lookupDbDir at a live/production LMDB (no writer
	// lock, physically cannot modify the data). Only affects the update
	// process's lookup attach; the generate phase opens its own DB read-write.
	if config.Appconf != nil {
		config.Appconf["lmdbReadonly"] = "yes"
	}

	svc, err := service.NewService(lookupDbDir, config)
	if err != nil {
		log.Printf("Warning: Cannot init lookup service: %v", err)
		return
	}

	if !svc.IsAvailable() {
		log.Printf("Warning: Lookup service not available")
		return
	}

	d.lookupService = svc
	log.Println("Lookup service initialized")
}

// closeLookupDB closes the lookup service
func (d *DataUpdate) closeLookupDB() {
	if d.lookupService != nil {
		d.lookupService.Close()
	}
}

// lookup looks up identifier in biobtree database and returns all results
// Uses the service package for database access
func (d *DataUpdate) lookup(identifier string) (*pbuf.Result, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}
	return d.lookupService.Lookup(identifier)
}

// lookupInDataset looks up identifier and returns the entry from the specified dataset
func (d *DataUpdate) lookupInDataset(identifier string, datasetID uint32) (*pbuf.XrefEntry, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}
	return d.lookupService.LookupInDataset(identifier, datasetID)
}

// lookupFullEntry fetches the full Xref with attributes for a specific identifier in a dataset
func (d *DataUpdate) lookupFullEntry(identifier string, datasetID uint32) (*pbuf.Xref, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}
	return d.lookupService.LookupFullEntry(identifier, datasetID)
}

// ontologyTermNames returns the lowercased name + synonyms of an ontology term
// (mondo/efo/...), cached per (datasetID, id). Used by collectOntologyIDs to
// verify an exact name/synonym match instead of accepting word-token text-search
// hits. The cache bounds cost to one full-entry fetch per distinct term.
func (d *DataUpdate) ontologyTermNames(identifier string, datasetID uint32) map[string]bool {
	key := strconv.FormatUint(uint64(datasetID), 10) + ":" + identifier
	if v, ok := d.ontologyNameCache.Load(key); ok {
		return v.(map[string]bool)
	}
	names := make(map[string]bool)
	if xref, err := d.lookupFullEntry(identifier, datasetID); err == nil && xref != nil {
		if o := xref.GetOntology(); o != nil {
			if n := strings.ToLower(strings.TrimSpace(o.Name)); n != "" {
				names[n] = true
			}
			for _, s := range o.Synonyms {
				if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
					names[s] = true
				}
			}
		}
	}
	d.ontologyNameCache.Store(key, names)
	return names
}

// lookupPage fetches a page of entries from the appropriate federation database
func (d *DataUpdate) lookupPage(pageKey string, datasetID uint32) (*pbuf.Xref, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}
	return d.lookupService.LookupPage(pageKey, datasetID)
}

// lookupHumanEntrezGene looks up a gene symbol and returns the HUMAN Entrez gene entry
// Uses the service's MapFilterLite function with taxonomy filter for reliable lookup
// Strategy: 1) Try >>entrez[filter] for direct matches (LOC genes, etc.)
//  2. If not found, try >>hgnc>>entrez for genes with HGNC entries (synonym resolution)
func (d *DataUpdate) lookupHumanEntrezGene(geneSymbol string, entrezDatasetID, taxDatasetID uint32) (*pbuf.XrefEntry, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}

	// First try: direct text search with filter (works for LOC genes, etc.)
	result, err := d.lookupService.MapFilterLite([]string{geneSymbol}, ">>entrez[entrez.tax_id==\"9606\"]", "")
	if err != nil {
		return nil, err
	}

	// Check for successful mapping
	// New lite format: targets are pipe-delimited strings, first field is the ID
	if result != nil && len(result.Mappings) > 0 {
		for _, mapping := range result.Mappings {
			if len(mapping.Targets) > 0 {
				targetID := extractIDFromLiteTarget(mapping.Targets[0])
				if targetID != "" {
					return &pbuf.XrefEntry{
						Dataset:    entrezDatasetID,
						Identifier: targetID,
					}, nil
				}
			}
		}
	}

	// Second try: via HGNC for synonym resolution (MT-RNR2 -> HGNC -> entrez 4550)
	// No filter needed since HGNC is human-only
	result, err = d.lookupService.MapFilterLite([]string{geneSymbol}, ">>hgnc>>entrez", "")
	if err != nil {
		return nil, err
	}

	if result != nil && len(result.Mappings) > 0 {
		for _, mapping := range result.Mappings {
			if len(mapping.Targets) > 0 {
				targetID := extractIDFromLiteTarget(mapping.Targets[0])
				if targetID != "" {
					return &pbuf.XrefEntry{
						Dataset:    entrezDatasetID,
						Identifier: targetID,
					}, nil
				}
			}
		}
	}

	//log.Printf("[DEBUG lookupHumanEntrezGene] No mapping found for gene symbol: %s", geneSymbol)
	return nil, nil // No human Entrez entry found
}

// lookupHumanEnsemblGene looks up a gene symbol and returns the HUMAN Ensembl gene entry
// Uses the service's MapFilterLite function with genome filter for reliable lookup
// Strategy: 1) Try >>ensembl[filter] for direct matches
//  2. If not found, try >>hgnc>>ensembl for genes with HGNC entries (synonym resolution)
func (d *DataUpdate) lookupHumanEnsemblGene(geneSymbol string, ensemblDatasetID uint32) (*pbuf.XrefEntry, error) {
	if d.lookupService == nil {
		return nil, fmt.Errorf("lookup service not available")
	}

	// First try: direct text search with filter
	result, err := d.lookupService.MapFilterLite([]string{geneSymbol}, ">>ensembl[ensembl.genome==\"homo_sapiens\"]", "")
	if err != nil {
		return nil, err
	}

	// Check for successful mapping
	// New lite format: targets are pipe-delimited strings, first field is the ID
	if result != nil && len(result.Mappings) > 0 {
		for _, mapping := range result.Mappings {
			if len(mapping.Targets) > 0 {
				// Extract ID from pipe-delimited target string (format: "id|name|...")
				targetID := extractIDFromLiteTarget(mapping.Targets[0])
				if targetID != "" {
					return &pbuf.XrefEntry{
						Dataset:    ensemblDatasetID,
						Identifier: targetID,
					}, nil
				}
			}
		}
	}

	// Second try: via HGNC for synonym resolution (MT-RNR2 -> HGNC -> ensembl)
	// No filter needed since HGNC is human-only
	result, err = d.lookupService.MapFilterLite([]string{geneSymbol}, ">>hgnc>>ensembl", "")
	if err != nil {
		return nil, err
	}

	if result != nil && len(result.Mappings) > 0 {
		for _, mapping := range result.Mappings {
			if len(mapping.Targets) > 0 {
				targetID := extractIDFromLiteTarget(mapping.Targets[0])
				if targetID != "" {
					return &pbuf.XrefEntry{
						Dataset:    ensemblDatasetID,
						Identifier: targetID,
					}, nil
				}
			}
		}
	}

	//log.Printf("[DEBUG lookupHumanEnsemblGene] No mapping found for gene symbol: %s", geneSymbol)
	return nil, nil // No human Ensembl entry found
}

// extractIDFromLiteTarget extracts the ID (first field) from a pipe-delimited lite target string
func extractIDFromLiteTarget(target string) string {
	if target == "" {
		return ""
	}
	idx := strings.Index(target, "|")
	if idx == -1 {
		return target // No pipe, entire string is the ID
	}
	return target[:idx]
}
