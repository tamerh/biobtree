package service

import (
	"biobtree/pbuf"
	"fmt"
	"strings"
)

// MapLiteResponse represents the LLM-friendly lite format response for map queries
type MapLiteResponse struct {
	Context    MapLiteContext `json:"context"`
	Stats      LiteStats      `json:"stats"`
	Pagination LitePagination `json:"pagination"`
	Schema     string         `json:"schema"`
	Mappings   []LiteMapping  `json:"mappings"`
	NotFound   []string       `json:"not_found,omitempty"`
}

// LiteMapping represents a single input-to-targets mapping group
type LiteMapping struct {
	Input   string   `json:"input"`   // Original search term
	Source  string   `json:"source"`  // Resolved source: "id|name"
	Targets []string `json:"targets"` // Target entries in pipe-delimited format
}

// MapLiteContext provides context about the map query
type MapLiteContext struct {
	Query         string `json:"query"`
	SourceDataset string `json:"source_dataset,omitempty"`
	TargetDataset string `json:"target_dataset,omitempty"`
}

// LiteStats provides summary statistics
type LiteStats struct {
	Queried int `json:"queried,omitempty"`
	Total   int `json:"total"`
	Mapped  int `json:"mapped,omitempty"`
}

// SearchLiteResponse represents the LLM-friendly lite format for search queries
type SearchLiteResponse struct {
	Context    SearchLiteContext `json:"context"`
	Stats      SearchLiteStats   `json:"stats"`
	Pagination LitePagination    `json:"pagination"`
	Schema     string            `json:"schema"`
	Data       []string          `json:"data"`
	// NotFound is set when an identifier-shaped query has no primary entity
	// match (gene/protein/disease/drug). Results may still contain
	// interaction/annotation rows, but the caller should not keep retrying
	// the same term as if it were a gene.
	NotFound []string `json:"not_found,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	// Provenance for identifier-shaped queries. MatchedNamespace is the
	// dataset of the top-ranked match; PeripheralMatch is true when the query
	// matched only non-core namespaces (e.g. vega transcripts) and no exact
	// core entity. MoreResults counts rows omitted by the relevance cap.
	MatchedNamespace string `json:"matched_namespace,omitempty"`
	PeripheralMatch  bool   `json:"peripheral_match,omitempty"`
	MoreResults      int    `json:"more_results,omitempty"`
}

// SearchLiteContext provides context about the search query
type SearchLiteContext struct {
	Query         string `json:"query"`
	DatasetFilter string `json:"dataset_filter,omitempty"`
}

// SearchLiteStats provides search statistics
type SearchLiteStats struct {
	Total int `json:"total"`
}

// LitePagination handles pagination state
type LitePagination struct {
	HasNext   bool   `json:"has_next"`
	NextToken string `json:"next_token,omitempty"`
}

// EntryLiteResponse represents the LLM-friendly lite format for entry queries
// Keeps full attributes but compacts cross-references to counts only
type EntryLiteResponse struct {
	Dataset     uint32      `json:"dataset"`
	DatasetName string      `json:"dataset_name"`
	Identifier  string      `json:"identifier"`
	Attributes  interface{} `json:"Attributes,omitempty"`
	Count       uint32      `json:"count"`
	Xrefs       XrefCounts  `json:"xrefs"`
}

// XrefCounts provides cross-reference counts by dataset
type XrefCounts struct {
	Total  int      `json:"total"`
	Schema string   `json:"schema"`
	Data   []string `json:"data"`
}

// GetCompactSchema returns pipe-delimited schema for a dataset
func GetCompactSchema(compactFields []string) string {
	if len(compactFields) == 0 {
		return "id"
	}
	return "id|" + strings.Join(compactFields, "|")
}

// GetCompactRow extracts compact fields from Xref as pipe-delimited string
func GetCompactRow(xref *pbuf.Xref, compactFields []string) string {
	if xref == nil {
		return ""
	}

	values := []string{escapePipe(xref.Identifier)}
	for _, field := range compactFields {
		val := extractField(xref, field)
		values = append(values, escapePipe(val))
	}
	return strings.Join(values, "|")
}

// extractField extracts a specific field value from an Xref
func extractField(xref *pbuf.Xref, field string) string {
	if xref == nil {
		return ""
	}

	// Try each attribute type
	if a := xref.GetOntology(); a != nil {
		return extractOntologyField(a, field)
	}
	if a := xref.GetHpoAttr(); a != nil {
		return extractHPOField(a, field)
	}
	if a := xref.GetHgnc(); a != nil {
		return extractHgncField(a, field)
	}
	if a := xref.GetEnsembl(); a != nil {
		return extractEnsemblField(a, field)
	}
	if a := xref.GetTaxonomy(); a != nil {
		return extractTaxonomyField(a, field)
	}
	if a := xref.GetUniprot(); a != nil {
		return extractUniprotField(a, field)
	}
	if a := xref.GetChembl(); a != nil {
		return extractChemblField(a, field)
	}
	if a := xref.GetReactome(); a != nil {
		return extractReactomeField(a, field)
	}
	if a := xref.GetClinvar(); a != nil {
		return extractClinvarField(a, field)
	}
	if a := xref.GetDbsnp(); a != nil {
		return extractDbsnpField(a, field)
	}
	if a := xref.GetEntrez(); a != nil {
		return extractEntrezField(a, field)
	}
	if a := xref.GetPdb(); a != nil {
		return extractPdbField(a, field)
	}
	if a := xref.GetPatent(); a != nil {
		return extractPatentField(a, field)
	}
	if a := xref.GetClinicalTrials(); a != nil {
		return extractClinicalTrialsField(a, field)
	}
	if a := xref.GetNcrnaDisease(); a != nil {
		return extractNcrnaDiseaseField(a, field)
	}
	if a := xref.GetNcrnaInteraction(); a != nil {
		return extractNcrnaInteractionField(a, field)
	}
	if a := xref.GetNcrnaDrug(); a != nil {
		return extractNcrnaDrugField(a, field)
	}
	if a := xref.GetAllianceDisease(); a != nil {
		return extractAllianceDiseaseField(a, field)
	}
	if a := xref.GetAlliancePhenotype(); a != nil {
		return extractAlliancePhenotypeField(a, field)
	}
	if a := xref.GetRefseq(); a != nil {
		return extractRefseqField(a, field)
	}
	if a := xref.GetRefseqExon(); a != nil {
		return extractRefSeqExonField(a, field)
	}
	if a := xref.GetIcd10(); a != nil {
		return extractIcd10Field(a, field)
	}
	if a := xref.GetIcd9(); a != nil {
		return extractIcd9Field(a, field)
	}
	if a := xref.GetChebi(); a != nil {
		return extractChebiField(a, field)
	}
	if a := xref.GetHmdb(); a != nil {
		return extractHmdbField(a, field)
	}
	if a := xref.GetInterpro(); a != nil {
		return extractInterproField(a, field)
	}
	if a := xref.GetPubchem(); a != nil {
		return extractPubchemField(a, field)
	}
	if a := xref.GetStringattr(); a != nil {
		return extractStringField(a, field)
	}
	if a := xref.GetStringInteraction(); a != nil {
		return extractStringInteractionField(a, field)
	}
	if a := xref.GetAlphafold(); a != nil {
		return extractAlphafoldField(a, field)
	}
	if a := xref.GetRnacentral(); a != nil {
		return extractRnacentralField(a, field)
	}
	if a := xref.GetLipidmaps(); a != nil {
		return extractLipidmapsField(a, field)
	}
	if a := xref.GetSwisslipids(); a != nil {
		return extractSwisslipidsField(a, field)
	}
	if a := xref.GetBgee(); a != nil {
		return extractBgeeField(a, field)
	}
	if a := xref.GetRhea(); a != nil {
		return extractRheaField(a, field)
	}
	if a := xref.GetGwasStudy(); a != nil {
		return extractGwasStudyField(a, field)
	}
	if a := xref.GetGwas(); a != nil {
		return extractGwasField(a, field)
	}
	if a := xref.GetIntact(); a != nil {
		return extractIntactField(a, field)
	}
	if a := xref.GetDiamondSimilarity(); a != nil {
		return extractDiamondSimilarityField(a, field)
	}
	if a := xref.GetEsm2Similarity(); a != nil {
		return extractEsm2SimilarityField(a, field)
	}
	if a := xref.GetAntibody(); a != nil {
		return extractAntibodyField(a, field)
	}
	if a := xref.GetPubchemActivity(); a != nil {
		return extractPubchemActivityField(a, field)
	}
	if a := xref.GetPubchemAssay(); a != nil {
		return extractPubchemAssayField(a, field)
	}
	if a := xref.GetMesh(); a != nil {
		return extractMeshField(a, field)
	}
	if a := xref.GetBgeeEvidence(); a != nil {
		return extractBgeeEvidenceField(a, field)
	}
	if a := xref.GetCellxgene(); a != nil {
		return extractCellxgeneField(a, field)
	}
	if a := xref.GetCellxgeneCelltype(); a != nil {
		return extractCellxgeneCelltypeField(a, field)
	}
	if a := xref.GetScxa(); a != nil {
		return extractScxaField(a, field)
	}
	if a := xref.GetScxaExpression(); a != nil {
		return extractScxaExpressionField(a, field)
	}
	if a := xref.GetScxaGeneExperiment(); a != nil {
		return extractScxaGeneExperimentField(a, field)
	}
	if a := xref.GetBiogrid(); a != nil {
		return extractBiogridField(a, field)
	}
	if a := xref.GetBiogridInteraction(); a != nil {
		return extractBiogridInteractionField(a, field)
	}
	if a := xref.GetCtdGeneInteraction(); a != nil {
		return extractCtdGeneInteractionField(a, field)
	}
	if a := xref.GetCtdDiseaseAssociation(); a != nil {
		return extractCtdDiseaseAssociationField(a, field)
	}
	if a := xref.GetFaers(); a != nil {
		return extractFaersField(a, field)
	}
	if a := xref.GetPanelapp(); a != nil {
		return extractPanelappField(a, field)
	}
	if a := xref.GetPanelappGene(); a != nil {
		return extractPanelappGeneField(a, field)
	}
	if a := xref.GetMavedb(); a != nil {
		return extractMavedbField(a, field)
	}
	if a := xref.GetConservation(); a != nil {
		return extractConservationField(a, field)
	}
	if a := xref.GetFaersReaction(); a != nil {
		return extractFaersReactionField(a, field)
	}
	if a := xref.GetUfeature(); a != nil {
		return extractUfeatureField(a, field)
	}
	if a := xref.GetCtd(); a != nil {
		return extractCtdField(a, field)
	}
	if a := xref.GetDrugcentral(); a != nil {
		return extractDrugcentralField(a, field)
	}
	if a := xref.GetGencc(); a != nil {
		return extractGenccField(a, field)
	}
	if a := xref.GetVega(); a != nil {
		return extractVegaField(a, field)
	}
	if a := xref.GetChipAtlasTfbs(); a != nil {
		return extractChipAtlasTfbsField(a, field)
	}
	if a := xref.GetWikipathways(); a != nil {
		return extractWikipathwaysField(a, field)
	}
	if a := xref.GetDbvar(); a != nil {
		return extractDbvarField(a, field)
	}
	if a := xref.GetGnomadSv(); a != nil {
		return extractGnomadSvField(a, field)
	}
	if a := xref.GetClingenGeneValidity(); a != nil {
		return extractClingenGeneValidityField(a, field)
	}
	if a := xref.GetClingenDosage(); a != nil {
		return extractClingenDosageField(a, field)
	}
	if a := xref.GetClingenVariant(); a != nil {
		return extractClingenVariantField(a, field)
	}
	if a := xref.GetGenerif(); a != nil {
		return extractGenerifField(a, field)
	}
	if a := xref.GetDepmap(); a != nil {
		return extractDepmapField(a, field)
	}
	if a := xref.GetDepmapDependency(); a != nil {
		return extractDepmapDependencyField(a, field)
	}
	if a := xref.GetGnomadConstraint(); a != nil {
		return extractGnomadConstraintField(a, field)
	}
	if a := xref.GetGnomadVariant(); a != nil {
		return extractGnomadVariantField(a, field)
	}
	if a := xref.GetBindingdb(); a != nil {
		return extractBindingdbField(a, field)
	}
	if a := xref.GetMsigdb(); a != nil {
		return extractMsigdbField(a, field)
	}
	if a := xref.GetAlphamissense(); a != nil {
		return extractAlphaMissenseField(a, field)
	}
	if a := xref.GetAlphamissenseTranscript(); a != nil {
		return extractAlphaMissenseTranscriptField(a, field)
	}
	if a := xref.GetRevel(); a != nil {
		return extractRevelField(a, field)
	}
	if a := xref.GetCadd(); a != nil {
		return extractCaddField(a, field)
	}
	if a := xref.GetGpnStar(); a != nil {
		return extractGpnStarField(a, field)
	}
	if a := xref.GetJasparTfbs(); a != nil {
		return extractJasparTfbsField(a, field)
	}
	if a := xref.GetGtex(); a != nil {
		return extractGtexField(a, field)
	}
	if a := xref.GetGtexEgene(); a != nil {
		return extractGtexEgeneField(a, field)
	}
	if a := xref.GetEsm1B(); a != nil {
		return extractEsm1bField(a, field)
	}
	if a := xref.GetSaprot(); a != nil {
		return extractSaprotField(a, field)
	}
	if a := xref.GetPharmgkb(); a != nil {
		return extractPharmgkbField(a, field)
	}
	if a := xref.GetPharmgkbGene(); a != nil {
		return extractPharmgkbGeneField(a, field)
	}
	if a := xref.GetPharmgkbClinical(); a != nil {
		return extractPharmgkbClinicalField(a, field)
	}
	if a := xref.GetPharmgkbVariant(); a != nil {
		return extractPharmgkbVariantField(a, field)
	}
	if a := xref.GetPharmgkbGuideline(); a != nil {
		return extractPharmgkbGuidelineField(a, field)
	}
	if a := xref.GetPharmgkbPathway(); a != nil {
		return extractPharmgkbPathwayField(a, field)
	}
	if a := xref.GetPharmgkbVarAnnotation(); a != nil {
		return extractPharmgkbVarAnnotationField(a, field)
	}
	if a := xref.GetHpa(); a != nil {
		return extractHpaField(a, field)
	}
	if a := xref.GetHpaExpression(); a != nil {
		return extractHpaExpressionField(a, field)
	}
	if a := xref.GetHpaPathology(); a != nil {
		return extractHpaPathologyField(a, field)
	}
	if a := xref.GetHpaAntibody(); a != nil {
		return extractHpaAntibodyField(a, field)
	}
	if a := xref.GetCollectri(); a != nil {
		return extractCollectriField(a, field)
	}
	if a := xref.GetSignor(); a != nil {
		return extractSignorField(a, field)
	}
	if a := xref.GetCorum(); a != nil {
		return extractCorumField(a, field)
	}
	if a := xref.GetBrenda(); a != nil {
		return extractBrendaField(a, field)
	}
	if a := xref.GetBrendaKinetics(); a != nil {
		return extractBrendaKineticsField(a, field)
	}
	if a := xref.GetBrendaInhibitor(); a != nil {
		return extractBrendaInhibitorField(a, field)
	}
	if a := xref.GetCellphonedb(); a != nil {
		return extractCellphonedbField(a, field)
	}
	if a := xref.GetOrphanet(); a != nil {
		return extractOrphanetField(a, field)
	}
	if a := xref.GetSpliceai(); a != nil {
		return extractSpliceAIField(a, field)
	}
	if a := xref.GetMirdb(); a != nil {
		return extractMiRDBField(a, field)
	}
	if a := xref.GetFantom5Promoter(); a != nil {
		return extractFantom5PromoterField(a, field)
	}
	if a := xref.GetFantom5Enhancer(); a != nil {
		return extractFantom5EnhancerField(a, field)
	}
	if a := xref.GetFantom5Gene(); a != nil {
		return extractFantom5GeneField(a, field)
	}
	if a := xref.GetJaspar(); a != nil {
		return extractJasparField(a, field)
	}
	if a := xref.GetEncodeCcre(); a != nil {
		return extractEncodeCcreField(a, field)
	}
	if a := xref.GetGnomadRmc(); a != nil {
		return extractGnomadRmcField(a, field)
	}
	if a := xref.GetGnomadGnocchi(); a != nil {
		return extractGnomadGnocchiField(a, field)
	}
	if a := xref.GetRepeat(); a != nil {
		return extractRepeatField(a, field)
	}
	if a := xref.GetPangolin(); a != nil {
		return extractPangolinField(a, field)
	}
	if a := xref.GetGtopdb(); a != nil {
		return extractGtopdbField(a, field)
	}
	if a := xref.GetGtopdbLigand(); a != nil {
		return extractGtopdbLigandField(a, field)
	}
	if a := xref.GetGtopdbInteraction(); a != nil {
		return extractGtopdbInteractionField(a, field)
	}
	if a := xref.GetCivic(); a != nil {
		return extractCivicField(a, field)
	}
	if a := xref.GetCivicVariant(); a != nil {
		return extractCivicVariantField(a, field)
	}
	if a := xref.GetCivicEvidence(); a != nil {
		return extractCivicEvidenceField(a, field)
	}
	if a := xref.GetCivicAssertion(); a != nil {
		return extractCivicAssertionField(a, field)
	}
	if a := xref.GetIntogen(); a != nil {
		return extractIntogenField(a, field)
	}
	if a := xref.GetCellosaurus(); a != nil {
		return extractCellosaurusField(a, field)
	}

	return ""
}

// extractOntologyField extracts a field from OntologyAttr
func extractOntologyField(a *pbuf.OntologyAttr, field string) string {
	switch field {
	case "type":
		return a.Type
	case "name":
		return a.Name
	default:
		return ""
	}
}

// extractHPOField extracts a field from HPOAttr
func extractHPOField(a *pbuf.HPOAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "definition":
		return a.Definition
	default:
		return ""
	}
}

// extractHgncField extracts a field from HgncAttr
func extractHgncField(a *pbuf.HgncAttr, field string) string {
	switch field {
	case "locus_group":
		return a.LocusGroup
	case "location":
		return a.Location
	case "locus_type":
		return a.LocusType
	case "status":
		return a.Status
	default:
		return ""
	}
}

// extractEnsemblField extracts a field from EnsemblAttr
func extractEnsemblField(a *pbuf.EnsemblAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "description":
		return a.Description
	case "biotype":
		return a.Biotype
	case "genome":
		return a.Genome
	case "strand":
		return a.Strand
	case "seq_region":
		return a.SeqRegion
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "frame":
		return fmt.Sprintf("%d", a.Frame)
	case "utr5Start":
		return fmt.Sprintf("%d", a.Utr5Start)
	case "utr5End":
		return fmt.Sprintf("%d", a.Utr5End)
	case "utr3Start":
		return fmt.Sprintf("%d", a.Utr3Start)
	case "utr3End":
		return fmt.Sprintf("%d", a.Utr3End)
	case "source":
		return a.Source
	case "mane_select":
		if a.ManeSelect {
			return "true"
		}
		return "false"
	case "mane_plus_clinical":
		if a.ManePlusClinical {
			return "true"
		}
		return "false"
	case "tsl":
		return a.Tsl
	default:
		return ""
	}
}

// extractTaxonomyField extracts a field from TaxoAttr
func extractTaxonomyField(a *pbuf.TaxoAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "common_name":
		return a.CommonName
	case "rank":
		return fmt.Sprintf("%d", a.Rank)
	case "taxonomic_division":
		return a.TaxonomicDivision
	default:
		return ""
	}
}

// extractUniprotField extracts a field from UniprotAttr
func extractUniprotField(a *pbuf.UniprotAttr, field string) string {
	switch field {
	case "reviewed":
		if a.Reviewed {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractChemblField extracts a field from ChemblAttr
func extractChemblField(a *pbuf.ChemblAttr, field string) string {
	// ChemblAttr has nested messages: molecule, target, assay, etc.
	// Most compact fields will be from molecule
	if mol := a.GetMolecule(); mol != nil {
		switch field {
		case "name":
			return mol.Name
		case "type":
			return mol.Type
		case "highestDevelopmentPhase":
			return fmt.Sprintf("%d", mol.HighestDevelopmentPhase)
		case "desc":
			return mol.Desc
		case "formula":
			return mol.Formula
		}
	}
	if tgt := a.GetTarget(); tgt != nil {
		switch field {
		case "title":
			return tgt.Title
		case "type":
			return tgt.Type
		}
	}
	if assay := a.GetAssay(); assay != nil {
		switch field {
		case "desc":
			return assay.Desc
		case "type":
			return assay.Type
		}
	}
	if act := a.GetActivity(); act != nil {
		switch field {
		case "type", "standard_type":
			return act.StandardType
		case "standard_value":
			return fmt.Sprintf("%.4g", act.StandardValue)
		case "standard_units":
			return act.StandardUnits
		case "pchembl":
			return fmt.Sprintf("%.2f", act.PChembl)
		}
	}
	if cl := a.GetCellLine(); cl != nil {
		switch field {
		case "desc":
			return cl.Desc
		case "cellosaurus_id":
			return cl.CellosaurusId
		case "efo":
			return cl.Efo
		case "clo":
			return cl.Clo
		case "tax":
			return cl.Tax
		}
	}
	if mec := a.GetMechanism(); mec != nil {
		switch field {
		case "mechanism_of_action":
			return mec.MechanismOfAction
		case "action_type":
			return mec.ActionType
		case "target_name":
			return mec.TargetName
		case "target_type":
			return mec.TargetType
		case "mechanism_comment":
			return mec.MechanismComment
		case "direct_interaction":
			if mec.DirectInteraction {
				return "true"
			}
			return "false"
		case "molecular_mechanism":
			if mec.MolecularMechanism {
				return "true"
			}
			return "false"
		}
	}
	return ""
}

// extractReactomeField extracts a field from ReactomePathwayAttr
func extractReactomeField(a *pbuf.ReactomePathwayAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "tax_id":
		return fmt.Sprintf("%d", a.TaxId)
	case "is_disease_pathway":
		if a.IsDiseasePathway {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractClinvarField extracts a field from ClinvarAttr
func extractClinvarField(a *pbuf.ClinvarAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "type":
		return a.Type
	case "germline_classification":
		return a.GermlineClassification
	case "variation_id":
		return a.VariationId
	case "chromosome":
		return a.Chromosome
	case "review_status":
		return a.ReviewStatus
	case "gene_symbol":
		return a.GeneSymbol
	case "number_submitters":
		if a.NumberSubmitters != 0 {
			return fmt.Sprintf("%d", a.NumberSubmitters)
		}
		return ""
	case "position_vcf":
		if a.PositionVcf != 0 {
			return fmt.Sprintf("%d", a.PositionVcf)
		}
		return ""
	case "reference_allele":
		return a.ReferenceAllele
	case "alternate_allele":
		return a.AlternateAllele
	default:
		return ""
	}
}

// extractDbsnpField extracts a field from DbsnpAttr
func extractDbsnpField(a *pbuf.DbsnpAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "ref_allele":
		return a.RefAllele
	case "alt_allele":
		return a.AltAllele
	case "rs_id":
		return a.RsId
	case "clinical_significance":
		return a.ClinicalSignificance
	case "variant_type":
		return a.VariantType
	case "variant_class":
		return a.VariantClass
	case "allele_frequency":
		if a.AlleleFrequency != 0 {
			return fmt.Sprintf("%g", a.AlleleFrequency)
		}
		return ""
	case "gnomad_frequency":
		if a.GnomadFrequency != 0 {
			return fmt.Sprintf("%g", a.GnomadFrequency)
		}
		return ""
	case "is_common":
		return fmt.Sprintf("%t", a.IsCommon)
	default:
		return ""
	}
}

// extractEntrezField extracts a field from EntrezAttr
func extractEntrezField(a *pbuf.EntrezAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "symbol":
		return a.Symbol
	case "type":
		return a.Type
	case "chromosome":
		return a.Chromosome
	default:
		return ""
	}
}

// extractPdbField extracts a field from PdbAttr
func extractPdbField(a *pbuf.PdbAttr, field string) string {
	switch field {
	case "title":
		return a.Title
	case "method":
		return a.Method
	case "resolution":
		return a.Resolution
	case "header":
		return a.Header
	case "molecule_type":
		return a.MoleculeType
	case "release_date":
		return a.ReleaseDate
	case "source_organism":
		return a.SourceOrganism
	case "chain_count":
		return fmt.Sprintf("%d", a.ChainCount)
	case "chains":
		return a.Chains
	case "chain_ranges":
		return a.ChainRanges
	default:
		return ""
	}
}

// extractClinicalTrialsField extracts a field from ClinicalTrialAttr
func extractClinicalTrialsField(a *pbuf.ClinicalTrialAttr, field string) string {
	switch field {
	case "brief_title":
		return a.BriefTitle
	case "overall_status":
		return a.OverallStatus
	case "phase":
		return a.Phase
	case "study_type":
		return a.StudyType
	case "conditions":
		return strings.Join(a.Conditions, ";")
	case "lead_sponsor":
		return a.LeadSponsor
	case "sponsors":
		return strings.Join(a.Sponsors, ";")
	case "intervention_names":
		// Drug/biological intervention names only, semicolon-joined (same
		// convention as CORUM subunit_genes). Surfaces the trial drugs on the
		// disease->trials map edge so Atlas needn't fetch each trial entry.
		// Dedup, preserve order.
		var names []string
		seen := make(map[string]bool)
		for _, iv := range a.Interventions {
			if iv == nil || iv.Name == "" {
				continue
			}
			if iv.Type != "DRUG" && iv.Type != "BIOLOGICAL" {
				continue
			}
			if seen[iv.Name] {
				continue
			}
			seen[iv.Name] = true
			names = append(names, iv.Name)
		}
		return strings.Join(names, ";")
	default:
		return ""
	}
}

// extractNcrnaDiseaseField extracts a field from NcrnaDiseaseAttr
func extractNcrnaDiseaseField(a *pbuf.NcrnaDiseaseAttr, field string) string {
	switch field {
	case "ncrna_symbol":
		return a.NcrnaSymbol
	case "ncrna_category":
		return a.NcrnaCategory
	case "species":
		return a.Species
	case "disease_name":
		return a.DiseaseName
	case "dysfunction_pattern":
		return a.DysfunctionPattern
	case "validated_method":
		return a.ValidatedMethod
	case "causality":
		return a.Causality
	case "clinical_application":
		return a.ClinicalApplication
	case "description":
		return a.Description
	case "source":
		return a.Source
	default:
		return ""
	}
}

// extractNcrnaInteractionField extracts a field from NcrnaInteractionAttr
func extractNcrnaInteractionField(a *pbuf.NcrnaInteractionAttr, field string) string {
	switch field {
	case "ncrna_name":
		return a.NcrnaName
	case "ncrna_type":
		return a.NcrnaType
	case "partner_name":
		return a.PartnerName
	case "partner_type":
		return a.PartnerType
	case "interaction_class":
		return a.InteractionClass
	case "level":
		return a.Level
	case "experiment":
		return a.Experiment
	case "datasource":
		return a.Datasource
	case "organism":
		return a.Organism
	case "tissue_or_cell":
		return a.TissueOrCell
	case "description":
		return a.Description
	case "source":
		return a.Source
	default:
		return ""
	}
}

// extractNcrnaDrugField extracts a field from NcrnaDrugAttr
func extractNcrnaDrugField(a *pbuf.NcrnaDrugAttr, field string) string {
	switch field {
	case "ncrna_name":
		return a.NcrnaName
	case "ncrna_type":
		return a.NcrnaType
	case "symbol":
		return a.Symbol
	case "drug_name":
		return a.DrugName
	case "drugbank_id":
		return a.DrugbankId
	case "relation":
		return a.Relation
	case "effect":
		return a.Effect
	case "target_gene":
		return a.TargetGene
	case "pathway":
		return a.Pathway
	case "fda":
		return a.Fda
	case "detection_method":
		return a.DetectionMethod
	case "condition":
		return a.Condition
	case "source":
		return a.Source
	default:
		return ""
	}
}

// extractAlliancePhenotypeField extracts a field from AlliancePhenotypeAttr
func extractAlliancePhenotypeField(a *pbuf.AlliancePhenotypeAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "species":
		return a.Species
	case "phenotype_term":
		return a.PhenotypeTerm
	case "phenotype_statement":
		return a.PhenotypeStatement
	case "evidence_code":
		return a.EvidenceCode
	case "source":
		return a.Source
	default:
		return ""
	}
}

// extractAllianceDiseaseField extracts a field from AllianceDiseaseAttr
func extractAllianceDiseaseField(a *pbuf.AllianceDiseaseAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "species":
		return a.Species
	case "association_type":
		return a.AssociationType
	case "disease_name":
		return a.DiseaseName
	case "evidence_code":
		return a.EvidenceCode
	case "source":
		return a.Source
	default:
		return ""
	}
}

// extractPanelappField extracts a field from PanelappAttr (MASTER, per-panel)
func extractPanelappField(a *pbuf.PanelappAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "disease_group":
		return a.DiseaseGroup
	case "disease_sub_group":
		return a.DiseaseSubGroup
	case "relevant_disorders":
		return a.RelevantDisorders
	case "version":
		return a.Version
	case "number_of_genes":
		return fmt.Sprintf("%d", a.NumberOfGenes)
	default:
		return ""
	}
}

// extractPanelappGeneField extracts a field from PanelappGeneAttr (CHILD, per gene)
func extractPanelappGeneField(a *pbuf.PanelappGeneAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "panel_name":
		return a.PanelName
	case "confidence":
		return a.Confidence
	case "mode_of_inheritance":
		return a.ModeOfInheritance
	default:
		return ""
	}
}

// extractMavedbField extracts a field from MavedbAttr (per scored MAVE variant)
func extractMavedbField(a *pbuf.MavedbAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "score_set":
		return a.ScoreSet
	case "score_set_title":
		return a.ScoreSetTitle
	case "hgvs_pro":
		return a.HgvsPro
	case "hgvs_nt":
		return a.HgvsNt
	case "hgvs_splice":
		return a.HgvsSplice
	case "score":
		return a.Score
	case "uniprot":
		return a.Uniprot
	case "category":
		return a.Category
	case "license":
		return a.License
	default:
		return ""
	}
}

// extractPatentField extracts a field from PatentAttr
func extractPatentField(a *pbuf.PatentAttr, field string) string {
	switch field {
	case "title":
		return a.Title
	case "country":
		return a.Country
	case "publication_date":
		return a.PublicationDate
	case "family_id":
		return a.FamilyId
	case "assignee":
		return strings.Join(a.Asignee, ";")
	default:
		return ""
	}
}

// extractRefseqField extracts a field from RefSeqAttr
func extractRefseqField(a *pbuf.RefSeqAttr, field string) string {
	switch field {
	case "symbol":
		return a.Symbol
	case "type":
		return a.Type
	case "status":
		return a.Status
	case "description":
		return a.Description
	case "chromosome":
		return a.Chromosome
	case "organism":
		return a.Organism
	case "is_mane_select":
		if a.IsManeSelect {
			return "true"
		}
		return "false"
	case "is_mane_plus_clinical":
		if a.IsManePlusClinical {
			return "true"
		}
		return "false"
	case "accession":
		return a.Accession
	case "version":
		return a.Version
	case "ensembl_transcript":
		return a.EnsemblTranscript
	case "ensembl_protein":
		return a.EnsemblProtein
	case "protein_accession":
		return a.ProteinAccession
	case "genomic_accession":
		return a.GenomicAccession
	case "seq_length":
		return fmt.Sprintf("%d", a.SeqLength)
	case "protein_length":
		return fmt.Sprintf("%d", a.ProteinLength)
	default:
		return ""
	}
}

// extractIcd9Field extracts a field from Icd9Attr
func extractIcd9Field(a *pbuf.Icd9Attr, field string) string {
	switch field {
	case "code":
		return a.Code
	case "code_compact":
		return a.CodeCompact
	case "description":
		return a.Description
	case "short_description":
		return a.ShortDescription
	case "parent_code":
		return a.ParentCode
	default:
		return ""
	}
}

// extractIcd10Field extracts a field from Icd10Attr
func extractIcd10Field(a *pbuf.Icd10Attr, field string) string {
	switch field {
	case "code":
		return a.Code
	case "code_compact":
		return a.CodeCompact
	case "description":
		return a.Description
	case "short_description":
		return a.ShortDescription
	case "billable":
		if a.Billable {
			return "true"
		}
		return "false"
	case "header":
		if a.Header {
			return "true"
		}
		return "false"
	case "parent_code":
		return a.ParentCode
	default:
		return ""
	}
}

// extractRefSeqExonField extracts a field from RefSeqExonAttr
func extractRefSeqExonField(a *pbuf.RefSeqExonAttr, field string) string {
	switch field {
	case "transcript":
		return a.Transcript
	case "transcript_base":
		return a.TranscriptBase
	case "exon_id":
		return a.ExonId
	case "exon_number":
		return fmt.Sprintf("%d", a.ExonNumber)
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "strand":
		return a.Strand
	case "coding":
		if a.Coding {
			return "true"
		}
		return "false"
	case "cds_start":
		return fmt.Sprintf("%d", a.CdsStart)
	case "cds_end":
		return fmt.Sprintf("%d", a.CdsEnd)
	default:
		return ""
	}
}

// extractChebiField extracts a field from ChebiAttr
func extractChebiField(a *pbuf.ChebiAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "formula":
		return a.Formula
	case "definition":
		return a.Definition
	case "smiles":
		return a.Smiles
	case "inchi_key":
		return a.InchiKey
	case "star_rating":
		return fmt.Sprintf("%d", a.StarRating)
	default:
		return ""
	}
}

// extractHmdbField extracts a field from HmdbAttr
func extractHmdbField(a *pbuf.HmdbAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "formula":
		return a.Formula
	case "iupac_name":
		return a.IupacName
	case "smiles":
		return a.Smiles
	case "inchi_key":
		return a.InchiKey
	case "diseases":
		return strings.Join(a.Diseases, ";")
	case "pathways":
		return strings.Join(a.Pathways, ";")
	case "biospecimens":
		return strings.Join(a.Biospecimens, ";")
	case "tissue_locations":
		return strings.Join(a.TissueLocations, ";")
	default:
		return ""
	}
}

// extractInterproField extracts a field from InterproAttr
func extractInterproField(a *pbuf.InterproAttr, field string) string {
	switch field {
	case "short_name":
		return a.ShortName
	case "type":
		return a.Type
	case "protein_count":
		return fmt.Sprintf("%d", a.ProteinCount)
	default:
		return ""
	}
}

// extractPubchemField extracts a field from PubchemAttr
func extractPubchemField(a *pbuf.PubchemAttr, field string) string {
	switch field {
	case "name", "title":
		return a.Title
	case "iupac_name":
		return a.IupacName
	case "formula", "molecular_formula":
		return a.MolecularFormula
	case "smiles":
		return a.Smiles
	case "inchi_key":
		return a.InchiKey
	case "is_fda_approved":
		if a.IsFdaApproved {
			return "true"
		}
		return "false"
	case "compound_type":
		return a.CompoundType
	case "synonyms":
		return strings.Join(a.Synonyms, ";")
	case "mesh_terms":
		return strings.Join(a.MeshTerms, ";")
	default:
		return ""
	}
}

// extractStringField extracts a field from StringAttr
func extractStringField(a *pbuf.StringAttr, field string) string {
	switch field {
	case "string_id":
		return a.StringId
	case "organism_taxid":
		return fmt.Sprintf("%d", a.OrganismTaxid)
	case "preferred_name":
		return a.PreferredName
	case "protein_size":
		return fmt.Sprintf("%d", a.ProteinSize)
	case "annotation":
		return a.Annotation
	case "interaction_count":
		return fmt.Sprintf("%d", a.InteractionCount)
	default:
		return ""
	}
}

// extractStringInteractionField extracts a field from StringInteractionAttr
func extractStringInteractionField(a *pbuf.StringInteractionAttr, field string) string {
	switch field {
	case "protein_a":
		return a.ProteinA
	case "protein_b":
		return a.ProteinB
	case "uniprot_a":
		return a.UniprotA
	case "uniprot_b":
		return a.UniprotB
	case "score":
		return fmt.Sprintf("%d", a.Score)
	case "has_experimental":
		if a.HasExperimental {
			return "true"
		}
		return "false"
	case "has_database":
		if a.HasDatabase {
			return "true"
		}
		return "false"
	case "has_textmining":
		if a.HasTextmining {
			return "true"
		}
		return "false"
	case "has_coexpression":
		if a.HasCoexpression {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// escapePipe escapes pipe characters in values
func escapePipe(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}

// ExtractSourceName gets the primary name from source Xref
func ExtractSourceName(xref *pbuf.Xref) string {
	if xref == nil {
		return ""
	}

	// Try each attribute type for name
	if a := xref.GetOntology(); a != nil {
		return a.Name
	}
	if a := xref.GetHpoAttr(); a != nil {
		return a.Name
	}
	if a := xref.GetHgnc(); a != nil {
		if len(a.Names) > 0 {
			return a.Names[0]
		}
	}
	if a := xref.GetEnsembl(); a != nil {
		return a.Name
	}
	if a := xref.GetVega(); a != nil {
		return a.Name
	}
	if a := xref.GetChipAtlasTfbs(); a != nil {
		return a.Tf
	}
	if a := xref.GetWikipathways(); a != nil {
		return a.Name
	}
	if a := xref.GetDbvar(); a != nil {
		if a.Svtype != "" {
			return a.Svtype + " " + a.Chromosome + ":" + fmt.Sprintf("%d-%d", a.Start, a.End)
		}
		return a.Description
	}
	if a := xref.GetGnomadSv(); a != nil {
		return a.Svtype + " " + a.Chromosome + ":" + fmt.Sprintf("%d-%d", a.Start, a.End)
	}
	if a := xref.GetUniprot(); a != nil {
		if len(a.Names) > 0 {
			return a.Names[0]
		}
	}
	if a := xref.GetChembl(); a != nil {
		if mol := a.GetMolecule(); mol != nil {
			return mol.Name
		}
	}
	if a := xref.GetReactome(); a != nil {
		return a.Name
	}
	if a := xref.GetClinvar(); a != nil {
		return a.Name
	}
	if a := xref.GetEntrez(); a != nil {
		return a.Name
	}
	if a := xref.GetPdb(); a != nil {
		return a.Title
	}
	if a := xref.GetChebi(); a != nil {
		return a.Name
	}
	if a := xref.GetInterpro(); a != nil {
		return a.ShortName
	}
	if a := xref.GetTaxonomy(); a != nil {
		return a.Name
	}
	if a := xref.GetBgee(); a != nil {
		return a.GeneName
	}
	if a := xref.GetPharmgkbGene(); a != nil {
		return a.Name
	}
	if a := xref.GetPharmgkb(); a != nil {
		return a.Name
	}
	if a := xref.GetHpa(); a != nil {
		return a.GeneName
	}
	if a := xref.GetHpaExpression(); a != nil {
		return a.EntityName
	}
	if a := xref.GetHpaPathology(); a != nil {
		return a.Cancer
	}
	if a := xref.GetHpaAntibody(); a != nil {
		return a.AntibodyId
	}
	if a := xref.GetPubchem(); a != nil {
		return a.Title
	}
	if a := xref.GetMesh(); a != nil {
		return a.DescriptorName
	}
	if a := xref.GetCtd(); a != nil {
		return a.ChemicalName
	}
	if a := xref.GetClinicalTrials(); a != nil {
		return a.BriefTitle
	}
	if a := xref.GetOrphanet(); a != nil {
		return a.Name
	}
	if a := xref.GetScxa(); a != nil {
		return a.Description
	}
	if a := xref.GetCtdGeneInteraction(); a != nil {
		// Format: "ChemicalName → GeneSymbol (Organism): Interaction"
		return fmt.Sprintf("%s → %s (%s): %s", a.ChemicalName, a.GeneSymbol, a.Organism, a.Interaction)
	}
	if a := xref.GetCtdDiseaseAssociation(); a != nil {
		// Format: "ChemicalName → DiseaseName [Evidence]: InferenceGenes"
		evidence := strings.Join(a.DirectEvidence, ";")
		genes := strings.Join(a.InferenceGeneSymbols, ";")
		return fmt.Sprintf("%s → %s [%s]: %s", a.ChemicalName, a.DiseaseName, evidence, genes)
	}
	if a := xref.GetFaers(); a != nil {
		// Format: "drug (n reports, m reactions)"
		return fmt.Sprintf("%s (%d reports, %d reactions)", a.DrugName, a.TotalReports, a.DistinctReactions)
	}
	if a := xref.GetFaersReaction(); a != nil {
		// Format: "reaction (n reports, PRR x.x)"
		return fmt.Sprintf("%s (%d reports, PRR %.1f)", a.Reaction, a.ReportCount, a.Prr)
	}
	if a := xref.GetCellosaurus(); a != nil {
		return a.Name
	}
	if a := xref.GetGtopdb(); a != nil {
		return a.Name
	}
	if a := xref.GetGtopdbLigand(); a != nil {
		return a.Name
	}
	if a := xref.GetGtopdbInteraction(); a != nil {
		return a.TargetName
	}
	if a := xref.GetCivic(); a != nil {
		return a.Name
	}
	if a := xref.GetCivicVariant(); a != nil {
		return a.Name
	}
	if a := xref.GetCivicEvidence(); a != nil {
		return a.MolecularProfile
	}
	if a := xref.GetCivicAssertion(); a != nil {
		return a.MolecularProfile
	}
	if a := xref.GetIntogen(); a != nil {
		return a.Symbol
	}
	if a := xref.GetClingenGeneValidity(); a != nil {
		return a.GeneSymbol
	}
	if a := xref.GetClingenDosage(); a != nil {
		return a.GeneSymbol
	}
	if a := xref.GetClingenVariant(); a != nil {
		return a.VariationName
	}
	if a := xref.GetGenerif(); a != nil {
		return a.Text
	}
	if a := xref.GetDepmap(); a != nil {
		return a.GeneSymbol
	}
	if a := xref.GetDepmapDependency(); a != nil {
		return a.CellLineName
	}
	if a := xref.GetGnomadConstraint(); a != nil {
		return a.GeneSymbol
	}

	return ""
}

// extractBgeeEvidenceField extracts a field from BgeeEvidenceAttr
func extractBgeeEvidenceField(a *pbuf.BgeeEvidenceAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "anatomical_entity_id":
		return a.AnatomicalEntityId
	case "anatomical_entity_name":
		return a.AnatomicalEntityName
	case "expression":
		return a.Expression
	case "call_quality":
		return a.CallQuality
	case "expression_score":
		return fmt.Sprintf("%.2f", a.ExpressionScore)
	case "expression_rank":
		return fmt.Sprintf("%.0f", a.ExpressionRank)
	case "fdr":
		return fmt.Sprintf("%.2e", a.Fdr)
	default:
		return ""
	}
}

// extractCellxgeneField extracts a field from CellxgeneAttr
func extractCellxgeneField(a *pbuf.CellxgeneAttr, field string) string {
	switch field {
	case "title":
		return a.Title
	case "collection_name":
		return a.CollectionName
	case "organism":
		return a.Organism
	case "cell_count":
		return fmt.Sprintf("%d", a.CellCount)
	default:
		return ""
	}
}

// extractCellxgeneCelltypeField extracts a field from CellxgeneCelltypeAttr
func extractCellxgeneCelltypeField(a *pbuf.CellxgeneCelltypeAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "definition":
		return a.Definition
	case "total_cells":
		return fmt.Sprintf("%d", a.TotalCells)
	default:
		return ""
	}
}

// extractScxaField extracts a field from ScxaAttr
func extractScxaField(a *pbuf.ScxaAttr, field string) string {
	switch field {
	case "experiment_accession":
		return a.ExperimentAccession
	case "description":
		return a.Description
	case "species":
		return a.Species
	case "number_of_cells":
		return fmt.Sprintf("%d", a.NumberOfCells)
	case "experiment_type":
		return a.ExperimentType
	default:
		return ""
	}
}

// extractScxaExpressionField extracts a field from ScxaExpressionAttr
func extractScxaExpressionField(a *pbuf.ScxaExpressionAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "gene_name":
		return a.GeneName
	case "total_experiments":
		return fmt.Sprintf("%d", a.TotalExperiments)
	case "marker_experiment_count":
		return fmt.Sprintf("%d", a.MarkerExperimentCount)
	case "max_mean_expression":
		return fmt.Sprintf("%.2f", a.MaxMeanExpression)
	default:
		return ""
	}
}

// extractScxaGeneExperimentField extracts a field from ScxaGeneExperimentAttr
func extractScxaGeneExperimentField(a *pbuf.ScxaGeneExperimentAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "experiment_id":
		return a.ExperimentId
	case "is_marker_in_experiment":
		if a.IsMarkerInExperiment {
			return "true"
		}
		return "false"
	case "marker_cluster_count":
		return fmt.Sprintf("%d", a.MarkerClusterCount)
	case "max_mean_expression":
		return fmt.Sprintf("%.2f", a.MaxMeanExpression)
	default:
		return ""
	}
}

// extractBiogridField extracts a field from BiogridAttr
func extractBiogridField(a *pbuf.BiogridAttr, field string) string {
	switch field {
	case "biogrid_id":
		return a.BiogridId
	case "interaction_count":
		return fmt.Sprintf("%d", a.InteractionCount)
	case "unique_partners":
		return fmt.Sprintf("%d", a.UniquePartners)
	case "physical_count":
		return fmt.Sprintf("%d", a.PhysicalCount)
	case "genetic_count":
		return fmt.Sprintf("%d", a.GeneticCount)
	default:
		return ""
	}
}

// extractBiogridInteractionField extracts a field from BiogridInteractionAttr
func extractBiogridInteractionField(a *pbuf.BiogridInteractionAttr, field string) string {
	switch field {
	case "interaction_id":
		return a.InteractionId
	case "interactor_a_symbol":
		return a.InteractorASymbol
	case "interactor_a_id":
		return a.InteractorAId
	case "interactor_a_organism":
		return fmt.Sprintf("%d", a.InteractorAOrganism)
	case "interactor_b_symbol":
		return a.InteractorBSymbol
	case "interactor_b_id":
		return a.InteractorBId
	case "interactor_b_organism":
		return fmt.Sprintf("%d", a.InteractorBOrganism)
	case "experimental_system":
		return a.ExperimentalSystem
	case "experimental_system_type":
		return a.ExperimentalSystemType
	case "author":
		return a.Author
	case "publication":
		return a.Publication
	case "score":
		return fmt.Sprintf("%.2f", a.Score)
	default:
		return ""
	}
}

// extractCtdGeneInteractionField extracts a field from CtdGeneInteractionAttr
func extractCtdGeneInteractionField(a *pbuf.CtdGeneInteractionAttr, field string) string {
	switch field {
	case "interaction_id":
		return a.InteractionId
	case "chemical_id":
		return a.ChemicalId
	case "chemical_name":
		return a.ChemicalName
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "organism":
		return a.Organism
	case "organism_id":
		return fmt.Sprintf("%d", a.OrganismId)
	case "interaction":
		return a.Interaction
	case "interaction_actions":
		return strings.Join(a.InteractionActions, ";")
	case "gene_forms":
		return a.GeneForms
	case "pubmed_count":
		return fmt.Sprintf("%d", a.PubmedCount)
	default:
		return ""
	}
}

// extractCtdDiseaseAssociationField extracts a field from CtdDiseaseAssociationAttr
func extractCtdDiseaseAssociationField(a *pbuf.CtdDiseaseAssociationAttr, field string) string {
	switch field {
	case "association_id":
		return a.AssociationId
	case "chemical_id":
		return a.ChemicalId
	case "chemical_name":
		return a.ChemicalName
	case "disease_name":
		return a.DiseaseName
	case "disease_id":
		return a.DiseaseId
	case "direct_evidence":
		return strings.Join(a.DirectEvidence, ";")
	case "inference_gene_symbols":
		return strings.Join(a.InferenceGeneSymbols, ";")
	case "inference_hgnc_ids":
		return strings.Join(a.InferenceHgncIds, ";")
	case "inference_score":
		return fmt.Sprintf("%.2f", a.InferenceScore)
	case "pubmed_count":
		return fmt.Sprintf("%d", a.PubmedCount)
	default:
		return ""
	}
}

// extractFaersField extracts a field from FaersAttr (MASTER, per-drug record)
func extractFaersField(a *pbuf.FaersAttr, field string) string {
	switch field {
	case "drug_name":
		return a.DrugName
	case "total_reports":
		return fmt.Sprintf("%d", a.TotalReports)
	case "distinct_reactions":
		return fmt.Sprintf("%d", a.DistinctReactions)
	case "serious_reports":
		return fmt.Sprintf("%d", a.SeriousReports)
	default:
		return ""
	}
}

// extractFaersReactionField extracts a field from FaersReactionAttr (CHILD,
// per drug,reaction record)
func extractFaersReactionField(a *pbuf.FaersReactionAttr, field string) string {
	switch field {
	case "reaction":
		return a.Reaction
	case "report_count":
		return fmt.Sprintf("%d", a.ReportCount)
	case "prr":
		return fmt.Sprintf("%.2f", a.Prr)
	case "serious_count":
		return fmt.Sprintf("%d", a.SeriousCount)
	case "outcome":
		return a.Outcome
	default:
		return ""
	}
}

// extractAlphafoldField extracts a field from AlphaFoldAttr
func extractAlphafoldField(a *pbuf.AlphaFoldAttr, field string) string {
	switch field {
	case "global_metric":
		return fmt.Sprintf("%.2f", a.GlobalMetric)
	case "fraction_plddt_very_high":
		return fmt.Sprintf("%.2f", a.FractionPlddtVeryHigh)
	case "fraction_plddt_confident":
		return fmt.Sprintf("%.2f", a.FractionPlddtConfident)
	case "fraction_plddt_low":
		return fmt.Sprintf("%.2f", a.FractionPlddtLow)
	case "fraction_plddt_very_low":
		return fmt.Sprintf("%.2f", a.FractionPlddtVeryLow)
	case "model_entity_id":
		return a.ModelEntityId
	case "gene":
		return a.Gene
	case "max_pae":
		return fmt.Sprintf("%.2f", a.MaxPae)
	case "mean_pae":
		return fmt.Sprintf("%.2f", a.MeanPae)
	case "fraction_pae_confident":
		return fmt.Sprintf("%.2f", a.FractionPaeConfident)
	case "version":
		return fmt.Sprintf("%d", a.Version)
	case "fragment_number":
		return fmt.Sprintf("%d", a.FragmentNumber)
	case "sequence_length":
		return fmt.Sprintf("%d", a.SequenceLength)
	case "plddt_start":
		return fmt.Sprintf("%d", a.PlddtStart)
	default:
		return ""
	}
}

// extractRnacentralField extracts a field from RnacentralAttr
func extractRnacentralField(a *pbuf.RnacentralAttr, field string) string {
	switch field {
	case "rna_type":
		return a.RnaType
	case "description":
		return a.Description
	case "length":
		return fmt.Sprintf("%d", a.Length)
	case "organism_count":
		return fmt.Sprintf("%d", a.OrganismCount)
	case "databases":
		return strings.Join(a.Databases, ";")
	case "is_active":
		if a.IsActive {
			return "true"
		}
		return "false"
	case "rfam_id":
		return a.RfamId
	case "rfam_description":
		return a.RfamDescription
	default:
		return ""
	}
}

// extractLipidmapsField extracts a field from LipidmapsAttr
func extractLipidmapsField(a *pbuf.LipidmapsAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "systematic_name":
		return a.SystematicName
	case "abbreviation":
		return a.Abbreviation
	case "category":
		return a.Category
	case "main_class":
		return a.MainClass
	case "sub_class":
		return a.SubClass
	case "exact_mass":
		return a.ExactMass
	case "formula":
		return a.Formula
	default:
		return ""
	}
}

// extractSwisslipidsField extracts a field from SwisslipidsAttr
func extractSwisslipidsField(a *pbuf.SwisslipidsAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "abbreviation":
		return a.Abbreviation
	case "category":
		return a.Category
	case "main_class":
		return a.MainClass
	case "sub_class":
		return a.SubClass
	case "level":
		return a.Level
	case "formula":
		return a.Formula
	case "mass":
		return a.Mass
	default:
		return ""
	}
}

// extractBgeeField extracts a field from BgeeAttr
func extractBgeeField(a *pbuf.BgeeAttr, field string) string {
	switch field {
	case "gene_name":
		return a.GeneName
	case "species":
		return a.Species
	case "expression_breadth":
		return a.ExpressionBreadth
	case "total_present_calls":
		return fmt.Sprintf("%d", a.TotalPresentCalls)
	case "total_absent_calls":
		return fmt.Sprintf("%d", a.TotalAbsentCalls)
	case "total_conditions":
		return fmt.Sprintf("%d", a.TotalConditions)
	case "max_expression_score":
		return fmt.Sprintf("%.2f", a.MaxExpressionScore)
	case "average_expression_score":
		return fmt.Sprintf("%.2f", a.AverageExpressionScore)
	case "gold_quality_count":
		return fmt.Sprintf("%d", a.GoldQualityCount)
	case "top_expressed_tissues":
		return strings.Join(a.TopExpressedTissues, ";")
	default:
		return ""
	}
}

// extractRheaField extracts a field from RheaAttr
func extractRheaField(a *pbuf.RheaAttr, field string) string {
	switch field {
	case "equation":
		return a.Equation
	case "direction":
		return a.Direction
	case "status":
		return a.Status
	case "is_transport":
		if a.IsTransport {
			return "true"
		}
		return "false"
	case "uniprot_count":
		return fmt.Sprintf("%d", a.UniprotCount)
	case "ec_numbers":
		return strings.Join(a.EcNumbers, ";")
	default:
		return ""
	}
}

// extractGwasStudyField extracts a field from GwasStudyAttr
func extractGwasStudyField(a *pbuf.GwasStudyAttr, field string) string {
	switch field {
	case "study_accession":
		return a.StudyAccession
	case "pubmed_id":
		return a.PubmedId
	case "first_author":
		return a.FirstAuthor
	case "publication_date":
		return a.PublicationDate
	case "journal":
		return a.Journal
	case "study":
		return a.Study
	case "disease_trait":
		return a.DiseaseTrait
	case "initial_sample_size":
		return a.InitialSampleSize
	default:
		return ""
	}
}

// extractGwasField extracts a field from GwasAttr
func extractGwasField(a *pbuf.GwasAttr, field string) string {
	switch field {
	case "snp_id":
		return a.SnpId
	case "study_accession":
		return a.StudyAccession
	case "disease_trait":
		return a.DiseaseTrait
	case "mapped_gene":
		return a.MappedGene
	case "chr_id":
		return a.ChrId
	case "chr_pos":
		return fmt.Sprintf("%d", a.ChrPos)
	case "p_value":
		return fmt.Sprintf("%e", a.PValue)
	case "or_beta":
		return fmt.Sprintf("%.4f", a.OrBeta)
	case "risk_allele_frequency":
		return fmt.Sprintf("%.4f", a.RiskAlleleFrequency)
	case "context":
		return a.Context
	default:
		return ""
	}
}

// extractIntactField extracts a field from IntactAttr
func extractIntactField(a *pbuf.IntactAttr, field string) string {
	switch field {
	case "interaction_id":
		return a.InteractionId
	case "protein_a":
		return a.ProteinA
	case "protein_a_gene":
		return a.ProteinAGene
	case "protein_b":
		return a.ProteinB
	case "protein_b_gene":
		return a.ProteinBGene
	case "detection_method":
		return a.DetectionMethod
	case "interaction_type":
		return a.InteractionType
	case "confidence_score":
		return fmt.Sprintf("%.3f", a.ConfidenceScore)
	default:
		return ""
	}
}

// extractDiamondSimilarityField extracts a field from DiamondSimilarityAttr
func extractDiamondSimilarityField(a *pbuf.DiamondSimilarityAttr, field string) string {
	switch field {
	case "protein_id":
		return a.ProteinId
	case "similarity_count":
		return fmt.Sprintf("%d", a.SimilarityCount)
	case "top_identity":
		return fmt.Sprintf("%.2f", a.TopIdentity)
	case "top_bitscore":
		return fmt.Sprintf("%.2f", a.TopBitscore)
	default:
		return ""
	}
}

// extractEsm2SimilarityField extracts a field from Esm2SimilarityAttr
func extractEsm2SimilarityField(a *pbuf.Esm2SimilarityAttr, field string) string {
	switch field {
	case "protein_id":
		return a.ProteinId
	case "similarity_count":
		return fmt.Sprintf("%d", a.SimilarityCount)
	case "top_similarity":
		return fmt.Sprintf("%.4f", a.TopSimilarity)
	case "avg_similarity":
		return fmt.Sprintf("%.4f", a.AvgSimilarity)
	default:
		return ""
	}
}

// extractAntibodyField extracts a field from AntibodyAttr
func extractAntibodyField(a *pbuf.AntibodyAttr, field string) string {
	switch field {
	case "source":
		return a.Source
	case "antibody_type":
		return a.AntibodyType
	case "inn_name":
		return a.InnName
	case "format":
		return a.Format
	case "isotype":
		return a.Isotype
	case "clinical_stage":
		return a.ClinicalStage
	case "status":
		return a.Status
	case "targets":
		return strings.Join(a.Targets, ";")
	default:
		return ""
	}
}

// extractPubchemActivityField extracts a field from PubchemActivityAttr
func extractPubchemActivityField(a *pbuf.PubchemActivityAttr, field string) string {
	switch field {
	case "activity_id":
		return a.ActivityId
	case "cid":
		return a.Cid
	case "aid":
		return a.Aid
	case "activity_outcome":
		return a.ActivityOutcome
	case "activity_type":
		return a.ActivityType
	case "value":
		return fmt.Sprintf("%.4f", a.Value)
	case "unit":
		return a.Unit
	case "protein_accession":
		return a.ProteinAccession
	default:
		return ""
	}
}

// extractPubchemAssayField extracts a field from PubchemAssayAttr
func extractPubchemAssayField(a *pbuf.PubchemAssayAttr, field string) string {
	switch field {
	case "aid":
		return a.Aid
	case "name":
		return a.Name
	case "source_name":
		return a.SourceName
	case "substance_type":
		return a.SubstanceType
	case "outcome_type":
		return a.OutcomeType
	case "tested_sids":
		return fmt.Sprintf("%d", a.TestedSids)
	case "active_sids":
		return fmt.Sprintf("%d", a.ActiveSids)
	case "hit_rate":
		return fmt.Sprintf("%.2f", a.HitRate)
	default:
		return ""
	}
}

// extractMeshField extracts a field from MeshAttr
func extractMeshField(a *pbuf.MeshAttr, field string) string {
	switch field {
	case "descriptor_ui":
		return a.DescriptorUi
	case "descriptor_name":
		return a.DescriptorName
	case "descriptor_class":
		return a.DescriptorClass
	case "scope_note":
		return a.ScopeNote
	case "is_supplementary":
		if a.IsSupplementary {
			return "true"
		}
		return "false"
	case "registry_number":
		return a.RegistryNumber
	case "tree_numbers":
		return strings.Join(a.TreeNumbers, ";")
	case "entry_terms":
		return strings.Join(a.EntryTerms, ";")
	case "pharmacological_actions":
		return strings.Join(a.PharmacologicalActions, ";")
	default:
		return ""
	}
}

// extractUfeatureField extracts a field from UniprotFeatureAttr
func extractUfeatureField(a *pbuf.UniprotFeatureAttr, field string) string {
	switch field {
	case "type":
		return a.Type
	case "description":
		return a.Description
	case "feature_id":
		return a.Id
	case "original":
		return a.Original
	case "variation":
		return a.Variation
	case "location_begin":
		if a.Location != nil {
			return fmt.Sprintf("%d", a.Location.Begin)
		}
		return ""
	case "location_end":
		if a.Location != nil {
			return fmt.Sprintf("%d", a.Location.End)
		}
		return ""
	case "ligand":
		return a.Ligand
	case "ligand_id":
		return a.LigandId
	default:
		return ""
	}
}

// extractCtdField extracts a field from CtdAttr
func extractCtdField(a *pbuf.CtdAttr, field string) string {
	switch field {
	case "chemical_name":
		return a.ChemicalName
	case "chemical_id":
		return a.ChemicalId
	case "cas_rn":
		return a.CasRn
	case "definition":
		return a.Definition
	case "pubchem_cid":
		return a.PubchemCid
	case "inchi_key":
		return a.InchiKey
	case "gene_interaction_count":
		return fmt.Sprintf("%d", a.GeneInteractionCount)
	case "disease_association_count":
		return fmt.Sprintf("%d", a.DiseaseAssociationCount)
	case "synonyms":
		return strings.Join(a.Synonyms, ";")
	default:
		return ""
	}
}

// extractDrugcentralField extracts a field from DrugcentralAttr
func extractDrugcentralField(a *pbuf.DrugcentralAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "inn":
		return a.Inn
	case "cas_rn":
		return a.CasRn
	case "inchikey":
		return a.Inchikey
	case "targets":
		return strings.Join(a.Targets, ";")
	case "moa_targets":
		return strings.Join(a.MoaTargets, ";")
	case "action_types":
		return strings.Join(a.ActionTypes, ";")
	case "target_count":
		return fmt.Sprintf("%d", a.TargetCount)
	case "fda_approved":
		return fmt.Sprintf("%t", a.FdaApproved)
	case "ema_approved":
		return fmt.Sprintf("%t", a.EmaApproved)
	case "pmda_approved":
		return fmt.Sprintf("%t", a.PmdaApproved)
	case "indications":
		return strings.Join(a.Indications, ";")
	case "atc_codes":
		return strings.Join(a.AtcCodes, ";")
	case "atc_classes":
		return strings.Join(a.AtcClasses, ";")
	default:
		return ""
	}
}

// extractGenccField extracts a field from GenccAttr
func extractGenccField(a *pbuf.GenccAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_curie":
		return a.GeneCurie
	case "disease_title":
		return a.DiseaseTitle
	case "disease_curie":
		return a.DiseaseCurie
	case "classification_title":
		return a.ClassificationTitle
	case "classification_curie":
		return a.ClassificationCurie
	case "moi_title":
		return a.MoiTitle
	case "moi_curie":
		return a.MoiCurie
	case "submitter_title":
		return a.SubmitterTitle
	case "uuid":
		return a.Uuid
	default:
		return ""
	}
}

// extractVegaField extracts a field from VegaAttr
func extractVegaField(a *pbuf.VegaAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "strand":
		return a.Strand
	case "biotype":
		return a.Biotype
	case "ensembl_id":
		return a.EnsemblId
	case "gene_id":
		return a.GeneId
	default:
		return ""
	}
}

// extractGnomadSvField extracts a field from GnomadSvAttr
func extractGnomadSvField(a *pbuf.GnomadSvAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "svtype":
		return a.Svtype
	case "svlen":
		return a.Svlen
	case "af":
		return a.Af
	case "ac":
		return a.Ac
	case "an":
		return a.An
	case "grpmax_af":
		return a.GrpmaxAf
	case "filters":
		return a.Filters
	case "cpx_type":
		return a.CpxType
	case "af_afr":
		return a.AfAfr
	case "af_amr":
		return a.AfAmr
	case "af_asj":
		return a.AfAsj
	case "af_eas":
		return a.AfEas
	case "af_fin":
		return a.AfFin
	case "af_mid":
		return a.AfMid
	case "af_nfe":
		return a.AfNfe
	case "af_rmi":
		return a.AfRmi
	case "af_sas":
		return a.AfSas
	case "predicted_genes":
		return strings.Join(a.PredictedGenes, ",")
	case "predicted_effects":
		return strings.Join(a.PredictedEffects, ",")
	case "intergenic":
		if a.Intergenic {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractDbvarField extracts a field from DbvarAttr
func extractDbvarField(a *pbuf.DbvarAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "svtype":
		return a.Svtype
	case "svlen":
		return a.Svlen
	case "clinical_significance":
		return a.ClinicalSignificance
	case "origin":
		return a.Origin
	case "phenotype_ids":
		return strings.Join(a.PhenotypeIds, ",")
	case "clinvar_accessions":
		return strings.Join(a.ClinvarAccessions, ",")
	case "region_id":
		return a.RegionId
	case "description":
		return a.Description
	case "somatic":
		if a.Somatic {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractWikipathwaysField extracts a field from WikipathwaysAttr
func extractWikipathwaysField(a *pbuf.WikipathwaysAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "species":
		return a.Species
	case "tax_id":
		return a.TaxId
	case "gene_count":
		return fmt.Sprintf("%d", a.GeneCount)
	case "release":
		return a.Release
	default:
		return ""
	}
}

// extractChipAtlasTfbsField extracts a field from ChipAtlasTfbsAttr
func extractChipAtlasTfbsField(a *pbuf.ChipAtlasTfbsAttr, field string) string {
	switch field {
	case "tf":
		return a.Tf
	case "genome":
		return a.Genome
	case "tax_id":
		return a.TaxId
	case "distance_kb":
		return fmt.Sprintf("%d", a.DistanceKb)
	case "target_count":
		return fmt.Sprintf("%d", a.TargetCount)
	case "experiment_count":
		return fmt.Sprintf("%d", a.ExperimentCount)
	case "cell_type_count":
		return fmt.Sprintf("%d", a.CellTypeCount)
	case "cell_types":
		return strings.Join(a.CellTypes, ",")
	case "top_targets_schema":
		return a.TopTargetsSchema
	case "top_targets":
		return strings.Join(a.TopTargets, ",")
	default:
		return ""
	}
}

// extractClingenGeneValidityField extracts a field from ClingenGeneValidityAttr
func extractClingenGeneValidityField(a *pbuf.ClingenGeneValidityAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_hgnc_id":
		return a.GeneHgncId
	case "disease_label":
		return a.DiseaseLabel
	case "disease_mondo_id":
		return a.DiseaseMondoId
	case "moi":
		return a.Moi
	case "classification":
		return a.Classification
	case "gcep":
		return a.Gcep
	default:
		return ""
	}
}

// extractClingenDosageField extracts a field from ClingenDosageAttr
func extractClingenDosageField(a *pbuf.ClingenDosageAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "haplo_score":
		return a.HaploScore
	case "haplo_label":
		return a.HaploLabel
	case "triplo_score":
		return a.TriploScore
	case "triplo_label":
		return a.TriploLabel
	default:
		return ""
	}
}

// extractClingenVariantField extracts a field from ClingenVariantAttr
func extractClingenVariantField(a *pbuf.ClingenVariantAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "disease":
		return a.Disease
	case "assertion":
		return a.Assertion
	case "vcep":
		return a.Vcep
	case "variation_name":
		return a.VariationName
	case "clinvar_variation_id":
		return a.ClinvarVariationId
	default:
		return ""
	}
}

// extractGenerifField extracts a field from GenerifAttr
func extractGenerifField(a *pbuf.GenerifAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "text":
		return a.Text
	case "pmids":
		return strings.Join(a.Pmids, ",")
	case "timestamp":
		return a.Timestamp
	case "tax_id":
		return a.TaxId
	default:
		return ""
	}
}

// extractDepmapField extracts a field from DepmapAttr
func extractDepmapField(a *pbuf.DepmapAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "mean_gene_effect":
		return fmt.Sprintf("%.3f", a.MeanGeneEffect)
	case "num_lines":
		return fmt.Sprintf("%d", a.NumLines)
	case "num_dependent":
		return fmt.Sprintf("%d", a.NumDependent)
	case "pct_dependent":
		return fmt.Sprintf("%.1f", a.PctDependent)
	case "common_essential":
		return fmt.Sprintf("%t", a.CommonEssential)
	case "strongly_selective":
		return fmt.Sprintf("%t", a.StronglySelective)
	default:
		return ""
	}
}

// extractDepmapDependencyField extracts a field from DepmapDependencyAttr
func extractDepmapDependencyField(a *pbuf.DepmapDependencyAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "model_id":
		return a.ModelId
	case "cell_line_name":
		return a.CellLineName
	case "rrid":
		return a.Rrid
	case "oncotree_lineage":
		return a.OncotreeLineage
	case "gene_effect":
		return fmt.Sprintf("%.3f", a.GeneEffect)
	default:
		return ""
	}
}

// extractGnomadConstraintField extracts a field from GnomadConstraintAttr.
// Metric doubles use %g and render "" when 0 (absent/skipped during parse).
func extractGnomadConstraintField(a *pbuf.GnomadConstraintAttr, field string) string {
	dbl := func(v float64) string {
		if v == 0 {
			return ""
		}
		return fmt.Sprintf("%g", v)
	}
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "transcript":
		return a.Transcript
	case "pli":
		return dbl(a.Pli)
	case "loeuf":
		return dbl(a.Loeuf)
	case "oe_lof":
		return dbl(a.OeLof)
	case "lof_z":
		return dbl(a.LofZ)
	case "oe_mis":
		return dbl(a.OeMis)
	case "mis_z":
		return dbl(a.MisZ)
	case "oe_syn":
		return dbl(a.OeSyn)
	case "syn_z":
		return dbl(a.SynZ)
	case "obs_lof":
		return fmt.Sprintf("%d", a.ObsLof)
	case "exp_lof":
		return dbl(a.ExpLof)
	case "constraint_flags":
		return a.ConstraintFlags
	default:
		return ""
	}
}

// extractBindingdbField extracts a field from BindingdbAttr
func extractBindingdbField(a *pbuf.BindingdbAttr, field string) string {
	switch field {
	case "bindingdb_id":
		return a.BindingdbId
	case "ligand_name":
		return a.LigandName
	case "target_name":
		return a.TargetName
	case "target_source_organism":
		return a.TargetSourceOrganism
	case "ki":
		return a.Ki
	case "ic50":
		return a.Ic50
	case "kd":
		return a.Kd
	case "ec50":
		return a.Ec50
	case "ph":
		return a.Ph
	case "temp_c":
		return a.TempC
	case "patent_number":
		return a.PatentNumber
	// Array fields (joined with ';', same convention as antibody targets) so the
	// map can recover a real chemical name for patent-only ligands whose
	// ligand_name is just a patent reference (Atlas issue #35).
	case "pubchem_cids":
		return strings.Join(a.PubchemCids, ";")
	case "chembl_ids":
		return strings.Join(a.ChemblIds, ";")
	case "chebi_ids":
		return strings.Join(a.ChebiIds, ";")
	case "uniprot_ids":
		return strings.Join(a.UniprotIds, ";")
	default:
		return ""
	}
}

// extractMsigdbField extracts a field from MsigdbAttr
func extractMsigdbField(a *pbuf.MsigdbAttr, field string) string {
	switch field {
	case "standard_name":
		return a.StandardName
	case "systematic_name":
		return a.SystematicName
	case "collection":
		return a.Collection
	case "description":
		return a.Description
	case "gene_count":
		return fmt.Sprintf("%d", a.GeneCount)
	case "pmid":
		return a.Pmid
	default:
		return ""
	}
}

// extractGnomadVariantField extracts a field from GnomadVariantAttr (per-variant,
// per-ancestry gnomAD v4 allele frequencies). Distinct from gnomad_constraint.
func extractGnomadVariantField(a *pbuf.GnomadVariantAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "ref_allele":
		return a.RefAllele
	case "alt_allele":
		return a.AltAllele
	case "af":
		return fmt.Sprintf("%g", a.Af)
	case "af_grpmax":
		return fmt.Sprintf("%g", a.AfGrpmax)
	case "grpmax_ancestry":
		return a.GrpmaxAncestry
	case "faf95_joint":
		return fmt.Sprintf("%g", a.Faf95Joint)
	case "faf99_joint":
		return fmt.Sprintf("%g", a.Faf99Joint)
	case "ac":
		return fmt.Sprintf("%d", a.Ac)
	case "an":
		return fmt.Sprintf("%d", a.An)
	case "ac_grpmax":
		return fmt.Sprintf("%d", a.AcGrpmax)
	case "an_grpmax":
		return fmt.Sprintf("%d", a.AnGrpmax)
	case "ac_exomes":
		return fmt.Sprintf("%d", a.AcExomes)
	case "an_exomes":
		return fmt.Sprintf("%d", a.AnExomes)
	case "af_exomes":
		return fmt.Sprintf("%g", a.AfExomes)
	case "ac_genomes":
		return fmt.Sprintf("%d", a.AcGenomes)
	case "an_genomes":
		return fmt.Sprintf("%d", a.AnGenomes)
	case "af_genomes":
		return fmt.Sprintf("%g", a.AfGenomes)
	case "faf95_exomes":
		return fmt.Sprintf("%g", a.Faf95Exomes)
	case "faf99_exomes":
		return fmt.Sprintf("%g", a.Faf99Exomes)
	case "faf95_genomes":
		return fmt.Sprintf("%g", a.Faf95Genomes)
	case "faf99_genomes":
		return fmt.Sprintf("%g", a.Faf99Genomes)
	case "af_afr":
		return fmt.Sprintf("%g", a.AfAfr)
	case "af_amr":
		return fmt.Sprintf("%g", a.AfAmr)
	case "af_eas":
		return fmt.Sprintf("%g", a.AfEas)
	case "af_nfe":
		return fmt.Sprintf("%g", a.AfNfe)
	case "af_sas":
		return fmt.Sprintf("%g", a.AfSas)
	case "af_fin":
		return fmt.Sprintf("%g", a.AfFin)
	case "af_asj":
		return fmt.Sprintf("%g", a.AfAsj)
	case "af_ami":
		return fmt.Sprintf("%g", a.AfAmi)
	case "af_mid":
		return fmt.Sprintf("%g", a.AfMid)
	case "af_remaining":
		return fmt.Sprintf("%g", a.AfRemaining)
	case "nhomalt":
		return fmt.Sprintf("%d", a.Nhomalt)
	case "ac_xx":
		return fmt.Sprintf("%d", a.AcXx)
	case "an_xx":
		return fmt.Sprintf("%d", a.AnXx)
	case "nhomalt_xx":
		return fmt.Sprintf("%d", a.NhomaltXx)
	case "ac_xy":
		return fmt.Sprintf("%d", a.AcXy)
	case "an_xy":
		return fmt.Sprintf("%d", a.AnXy)
	case "nhomalt_xy":
		return fmt.Sprintf("%d", a.NhomaltXy)
	case "filters":
		return a.Filters
	case "exomes_filters":
		return a.ExomesFilters
	case "genomes_filters":
		return a.GenomesFilters
	case "is_mito":
		return fmt.Sprintf("%t", a.IsMito)
	case "ac_hom":
		return fmt.Sprintf("%d", a.AcHom)
	case "ac_het":
		return fmt.Sprintf("%d", a.AcHet)
	case "af_hom":
		return fmt.Sprintf("%g", a.AfHom)
	case "af_het":
		return fmt.Sprintf("%g", a.AfHet)
	case "max_heteroplasmy":
		return fmt.Sprintf("%g", a.MaxHeteroplasmy)
	default:
		return ""
	}
}

// extractAlphaMissenseField extracts a field from AlphaMissenseAttr
func extractAlphaMissenseField(a *pbuf.AlphaMissenseAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "protein_variant":
		return a.ProteinVariant
	case "am_pathogenicity":
		return fmt.Sprintf("%.3f", a.AmPathogenicity)
	case "am_class":
		return a.AmClass
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "uniprot_id":
		return a.UniprotId
	default:
		return ""
	}
}

// extractAlphaMissenseTranscriptField extracts a field from AlphaMissenseTranscriptAttr
func extractAlphaMissenseTranscriptField(a *pbuf.AlphaMissenseTranscriptAttr, field string) string {
	switch field {
	case "transcript_id":
		return a.TranscriptId
	case "mean_am_pathogenicity":
		return fmt.Sprintf("%.3f", a.MeanAmPathogenicity)
	default:
		return ""
	}
}

// extractConservationField extracts a field from ConservationAttr (per-position
// phyloP / GERP / phastCons; keyed chr:pos)
func extractConservationField(a *pbuf.ConservationAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "phylop":
		return fmt.Sprintf("%.3f", a.Phylop)
	case "gerp":
		return fmt.Sprintf("%.3f", a.Gerp)
	case "phastcons":
		return fmt.Sprintf("%.3f", a.Phastcons)
	default:
		return ""
	}
}

// extractSaprotField extracts a field from SaprotAttr (structure-aware protein-LM
// variant effect; keyed uniprot:protein_variant).
func extractSaprotField(a *pbuf.SaprotAttr, field string) string {
	switch field {
	case "saprot_llr":
		return fmt.Sprintf("%.3f", a.SaprotLlr)
	case "protein_variant":
		return a.ProteinVariant
	case "uniprot_id":
		return a.UniprotId
	case "gene_symbol":
		return a.GeneSymbol
	case "position":
		return fmt.Sprintf("%d", a.Position)
	default:
		return ""
	}
}

// extractEsm1bField extracts a field from Esm1BAttr (protein-LM variant effect;
// keyed uniprot:protein_variant).
func extractEsm1bField(a *pbuf.Esm1BAttr, field string) string {
	switch field {
	case "esm1b_llr":
		return fmt.Sprintf("%.3f", a.Esm1BLlr)
	case "protein_variant":
		return a.ProteinVariant
	case "uniprot_id":
		return a.UniprotId
	case "gene_symbol":
		return a.GeneSymbol
	case "position":
		return fmt.Sprintf("%d", a.Position)
	default:
		return ""
	}
}

// extractCaddField extracts a field from CaddAttr (CADD deleteriousness;
// keyed chr:pos:ref:alt, phred only).
func extractCaddField(a *pbuf.CaddAttr, field string) string {
	switch field {
	case "phred":
		return a.Phred
	}
	return ""
}

// extractGpnStarField extracts a field from GpnStarAttr (GPN-Star genomic-LM score;
// keyed chr:pos:ref:alt, score only).
func extractGpnStarField(a *pbuf.GpnStarAttr, field string) string {
	switch field {
	case "score":
		return a.Score
	case "abs_llr":
		return a.AbsLlr
	case "entropy":
		return a.Entropy
	}
	return ""
}

// extractJasparTfbsField extracts a field from JasparTfbsAttr (Ensembl
// Regulatory Build TF binding-site motif feature).
func extractJasparTfbsField(a *pbuf.JasparTfbsAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "score":
		return a.Score
	case "strand":
		return a.Strand
	case "binding_matrix_id":
		return a.BindingMatrixId
	case "transcription_factors":
		return strings.Join(a.TranscriptionFactors, ",")
	}
	return ""
}

// extractGtexField summarizes GtexAttr (GTEx cis-QTL associations) for compact
// mode: counts and the distinct genes/tissues across its associations.
func extractGtexField(a *pbuf.GtexAttr, field string) string {
	switch field {
	case "qtl_count":
		return fmt.Sprintf("%d", len(a.Associations))
	case "genes":
		seen := map[string]bool{}
		var out []string
		for _, s := range a.Associations {
			if s.GeneId != "" && !seen[s.GeneId] {
				seen[s.GeneId] = true
				out = append(out, s.GeneId)
			}
		}
		return strings.Join(out, ",")
	case "tissues":
		seen := map[string]bool{}
		var out []string
		for _, s := range a.Associations {
			if s.Tissue != "" && !seen[s.Tissue] {
				seen[s.Tissue] = true
				out = append(out, s.Tissue)
			}
		}
		return strings.Join(out, ",")
	case "qtl_types":
		seen := map[string]bool{}
		var out []string
		for _, s := range a.Associations {
			if s.QtlType != "" && !seen[s.QtlType] {
				seen[s.QtlType] = true
				out = append(out, s.QtlType)
			}
		}
		return strings.Join(out, ",")
	}
	return ""
}

// extractGtexEgeneField summarizes GtexEgeneAttr (GTEx gene-level eGene/sGene)
// for compact mode: gene symbol, the tissues where the gene is a significant
// eGene/sGene, and the QTL types present.
func extractGtexEgeneField(a *pbuf.GtexEgeneAttr, field string) string {
	switch field {
	case "gene_name":
		return a.GeneName
	case "egene_count":
		n := 0
		for _, t := range a.Tissues {
			if t.IsEgene {
				n++
			}
		}
		return fmt.Sprintf("%d", n)
	case "egene_tissues":
		seen := map[string]bool{}
		var out []string
		for _, t := range a.Tissues {
			if t.IsEgene && t.Tissue != "" && !seen[t.Tissue] {
				seen[t.Tissue] = true
				out = append(out, t.Tissue)
			}
		}
		return strings.Join(out, ",")
	case "qtl_types":
		seen := map[string]bool{}
		var out []string
		for _, t := range a.Tissues {
			if t.QtlType != "" && !seen[t.QtlType] {
				seen[t.QtlType] = true
				out = append(out, t.QtlType)
			}
		}
		return strings.Join(out, ",")
	}
	return ""
}

// extractRevelField extracts a field from RevelAttr (ensemble missense
// pathogenicity; keyed chr:pos:ref:alt).
func extractRevelField(a *pbuf.RevelAttr, field string) string {
	switch field {
	case "revel":
		return fmt.Sprintf("%.3f", a.Revel)
	case "aaref":
		return a.Aaref
	case "aaalt":
		return a.Aaalt
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "ref_allele":
		return a.RefAllele
	case "alt_allele":
		return a.AltAllele
	default:
		return ""
	}
}

// extractPharmgkbField extracts a field from PharmgkbAttr
func extractPharmgkbField(a *pbuf.PharmgkbAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "pharmgkb_id":
		return a.PharmgkbId
	case "type":
		return a.Type
	case "clinical_annotation_count":
		return fmt.Sprintf("%d", a.ClinicalAnnotationCount)
	case "variant_annotation_count":
		return fmt.Sprintf("%d", a.VariantAnnotationCount)
	case "pathway_count":
		return fmt.Sprintf("%d", a.PathwayCount)
	default:
		return ""
	}
}

// extractPharmgkbGeneField extracts a field from PharmgkbGeneAttr
func extractPharmgkbGeneField(a *pbuf.PharmgkbGeneAttr, field string) string {
	switch field {
	case "symbol":
		return a.Symbol
	case "name":
		return a.Name
	case "pharmgkb_id":
		return a.PharmgkbId
	case "is_vip":
		if a.IsVip {
			return "true"
		}
		return "false"
	case "has_variant_annotation":
		if a.HasVariantAnnotation {
			return "true"
		}
		return "false"
	case "has_cpic_guideline":
		if a.HasCpicGuideline {
			return "true"
		}
		return "false"
	case "chromosome":
		return a.Chromosome
	default:
		return ""
	}
}

// extractPharmgkbClinicalField extracts a field from PharmgkbClinicalAttr
func extractPharmgkbClinicalField(a *pbuf.PharmgkbClinicalAttr, field string) string {
	switch field {
	case "variant":
		return a.Variant
	case "gene":
		return a.Gene
	case "type":
		return a.Type
	case "level_of_evidence":
		return a.LevelOfEvidence
	case "chemicals":
		return strings.Join(a.Chemicals, ";")
	case "phenotypes":
		return strings.Join(a.Phenotypes, ";")
	default:
		return ""
	}
}

// extractPharmgkbVariantField extracts a field from PharmgkbVariantAttr
func extractPharmgkbVariantField(a *pbuf.PharmgkbVariantAttr, field string) string {
	switch field {
	case "variant_name":
		return a.VariantName
	case "variant_id":
		return a.VariantId
	case "gene_symbols":
		return strings.Join(a.GeneSymbols, ";")
	case "location":
		return a.Location
	case "level_of_evidence":
		return a.LevelOfEvidence
	case "score":
		return fmt.Sprintf("%.2f", a.Score)
	case "clinical_annotation_count":
		return fmt.Sprintf("%d", a.ClinicalAnnotationCount)
	case "guideline_annotation_count":
		return fmt.Sprintf("%d", a.GuidelineAnnotationCount)
	case "associated_drugs":
		return strings.Join(a.AssociatedDrugs, ";")
	default:
		return ""
	}
}

// extractPharmgkbGuidelineField extracts a field from PharmgkbGuidelineAttr
func extractPharmgkbGuidelineField(a *pbuf.PharmgkbGuidelineAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "guideline_id":
		return a.GuidelineId
	case "source":
		return a.Source
	case "gene_symbols":
		return strings.Join(a.GeneSymbols, ";")
	case "chemical_names":
		return strings.Join(a.ChemicalNames, ";")
	case "has_dosing_info":
		if a.HasDosingInfo {
			return "true"
		}
		return "false"
	case "has_recommendation":
		if a.HasRecommendation {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractPharmgkbPathwayField extracts a field from PharmgkbPathwayAttr
func extractPharmgkbPathwayField(a *pbuf.PharmgkbPathwayAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "pathway_id":
		return a.PathwayId
	case "is_pharmacokinetic":
		if a.IsPharmacokinetic {
			return "true"
		}
		return "false"
	case "is_pharmacodynamic":
		if a.IsPharmacodynamic {
			return "true"
		}
		return "false"
	case "gene_symbols":
		return strings.Join(a.GeneSymbols, ";")
	case "chemical_names":
		return strings.Join(a.ChemicalNames, ";")
	case "disease_names":
		return strings.Join(a.DiseaseNames, ";")
	default:
		return ""
	}
}

// extractPharmgkbVarAnnotationField extracts a field from PharmgkbVarAnnotationAttr
func extractPharmgkbVarAnnotationField(a *pbuf.PharmgkbVarAnnotationAttr, field string) string {
	switch field {
	case "variant_annotation_id":
		return a.VariantAnnotationId
	case "annotation_type":
		return a.AnnotationType
	case "variant":
		return a.Variant
	case "gene":
		return a.Gene
	case "drugs":
		return strings.Join(a.Drugs, ";")
	case "pmid":
		return a.Pmid
	case "phenotype_category":
		return a.PhenotypeCategory
	case "significance":
		return a.Significance
	case "sentence":
		return a.Sentence
	case "notes":
		return a.Notes
	case "alleles":
		return a.Alleles
	case "specialty_population":
		return a.SpecialtyPopulation
	case "metabolizer_types":
		return a.MetabolizerTypes
	case "is_associated":
		return a.IsAssociated
	case "direction_of_effect":
		return a.DirectionOfEffect
	case "comparison_alleles":
		return a.ComparisonAlleles
	case "comparison_metabolizer":
		return a.ComparisonMetabolizer
	case "phenotype":
		return a.Phenotype
	case "side_effect_efficacy":
		return a.SideEffectEfficacy
	case "pd_pk_terms":
		return a.PdPkTerms
	case "assay_type":
		return a.AssayType
	case "functional_terms":
		return a.FunctionalTerms
	case "cell_type":
		return a.CellType
	case "study_parameter_count":
		return fmt.Sprintf("%d", a.StudyParameterCount)
	default:
		return ""
	}
}

// extractHpaField extracts a field from HpaAttr (gene card)
func extractHpaField(a *pbuf.HpaAttr, field string) string {
	switch field {
	case "gene_name":
		return a.GeneName
	case "gene_id":
		return a.GeneId
	case "uniprot":
		return a.Uniprot
	case "entrez":
		return a.Entrez
	case "chromosome":
		return a.Chromosome
	case "protein_classes":
		return strings.Join(a.ProteinClasses, ";")
	case "protein_evidence":
		return a.ProteinEvidence
	case "predicted_location":
		return a.PredictedLocation
	case "subcellular_main":
		return strings.Join(a.SubcellularMain, ";")
	case "subcellular_additional":
		return strings.Join(a.SubcellularAdditional, ";")
	case "secretome_location":
		return a.SecretomeLocation
	case "rna_tissue_specificity":
		return a.RnaTissueSpecificity
	case "rna_tissue_distribution":
		return a.RnaTissueDistribution
	case "rna_single_cell_specificity":
		return a.RnaSingleCellSpecificity
	case "rna_cancer_specificity":
		return a.RnaCancerSpecificity
	case "rna_blood_specificity":
		return a.RnaBloodSpecificity
	case "reliability_ih":
		return a.ReliabilityIh
	case "reliability_if":
		return a.ReliabilityIf
	case "top_tissues":
		return strings.Join(a.TopTissues, ";")
	case "top_cell_types":
		return strings.Join(a.TopCellTypes, ";")
	default:
		return ""
	}
}

// extractHpaExpressionField extracts a field from HpaExpressionAttr
func extractHpaExpressionField(a *pbuf.HpaExpressionAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "entity_id":
		return a.EntityId
	case "entity_name":
		return a.EntityName
	case "axis":
		return a.Axis
	case "ntpm":
		return fmt.Sprintf("%.1f", a.Ntpm)
	case "protein_level":
		return a.ProteinLevel
	case "reliability":
		return a.Reliability
	case "cell_levels":
		return strings.Join(a.CellLevels, ";")
	default:
		return ""
	}
}

// extractHpaPathologyField extracts a field from HpaPathologyAttr
func extractHpaPathologyField(a *pbuf.HpaPathologyAttr, field string) string {
	switch field {
	case "gene_id":
		return a.GeneId
	case "cancer":
		return a.Cancer
	case "cancer_id":
		return a.CancerId
	case "is_prognostic":
		if a.IsPrognostic {
			return "true"
		}
		return "false"
	case "prognostic_type":
		return a.PrognosticType
	case "prognostic":
		return a.Prognostic
	case "p_value":
		return fmt.Sprintf("%g", a.PValue)
	case "data_source":
		return a.DataSource
	case "expression_summary":
		return strings.Join(a.ExpressionSummary, ";")
	default:
		return ""
	}
}

// extractHpaAntibodyField extracts a field from HpaAntibodyAttr
func extractHpaAntibodyField(a *pbuf.HpaAntibodyAttr, field string) string {
	switch field {
	case "antibody_id":
		return a.AntibodyId
	case "gene":
		return a.Gene
	case "gene_id":
		return a.GeneId
	case "reliability_ih":
		return a.ReliabilityIh
	case "reliability_if":
		return a.ReliabilityIf
	case "rrid":
		return a.Rrid
	case "release_version":
		return a.ReleaseVersion
	default:
		return ""
	}
}

// extractCollectriField extracts a field from CollecTriAttr
func extractCollectriField(a *pbuf.CollecTriAttr, field string) string {
	switch field {
	case "tf_gene":
		return a.TfGene
	case "target_gene":
		return a.TargetGene
	case "tf_hgnc":
		return a.TfHgnc
	case "target_hgnc":
		return a.TargetHgnc
	case "regulation":
		return a.Regulation
	case "confidence":
		return a.Confidence
	case "sources":
		return strings.Join(a.Sources, ";")
	default:
		return ""
	}
}

// extractSignorField extracts a field from SignorAttr
func extractSignorField(a *pbuf.SignorAttr, field string) string {
	switch field {
	case "entity_a":
		return a.EntityA
	case "entity_b":
		return a.EntityB
	case "effect":
		return a.Effect
	case "mechanism":
		return a.Mechanism
	case "direct":
		if a.Direct {
			return "true"
		}
		return "false"
	case "score":
		return fmt.Sprintf("%.2f", a.Score)
	case "type_a":
		return a.TypeA
	case "type_b":
		return a.TypeB
	default:
		return ""
	}
}

// extractCorumField extracts a field from CorumAttr
func extractCorumField(a *pbuf.CorumAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "organism":
		return a.Organism
	case "subunit_count":
		return fmt.Sprintf("%d", a.SubunitCount)
	case "subunit_genes":
		return strings.Join(a.SubunitGenes, ";")
	case "cell_line":
		return a.CellLine
	case "comment_disease":
		return a.CommentDisease
	case "has_drug_targets":
		if a.HasDrugTargets {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractBrendaField extracts a field from BrendaAttr
func extractBrendaField(a *pbuf.BrendaAttr, field string) string {
	switch field {
	case "recommended_name":
		return a.RecommendedName
	case "systematic_name":
		return a.SystematicName
	case "organism_count":
		return fmt.Sprintf("%d", a.OrganismCount)
	case "substrate_count":
		return fmt.Sprintf("%d", a.SubstrateCount)
	case "inhibitor_count":
		return fmt.Sprintf("%d", a.InhibitorCount)
	case "km_count":
		return fmt.Sprintf("%d", a.KmCount)
	case "kcat_count":
		return fmt.Sprintf("%d", a.KcatCount)
	default:
		return ""
	}
}

// extractBrendaKineticsField extracts a field from BrendaKineticsAttr
// formatFloat returns "0" for zero values, otherwise formats with precision
func formatFloat(v float64) string {
	if v == 0 {
		return "0"
	}
	return fmt.Sprintf("%.4f", v)
}

func extractBrendaKineticsField(a *pbuf.BrendaKineticsAttr, field string) string {
	switch field {
	case "ec_number":
		return a.EcNumber
	case "substrate":
		return a.Substrate
	case "substrate_type":
		return a.SubstrateType
	case "km_count":
		return fmt.Sprintf("%d", a.KmCount)
	case "kcat_count":
		return fmt.Sprintf("%d", a.KcatCount)
	case "min_km":
		return formatFloat(a.MinKm)
	case "max_km":
		return formatFloat(a.MaxKm)
	default:
		return ""
	}
}

// extractBrendaInhibitorField extracts a field from BrendaInhibitorAttr
func extractBrendaInhibitorField(a *pbuf.BrendaInhibitorAttr, field string) string {
	switch field {
	case "ec_number":
		return a.EcNumber
	case "inhibitor":
		return a.Inhibitor
	case "ki_count":
		return fmt.Sprintf("%d", a.KiCount)
	case "ic50_count":
		return fmt.Sprintf("%d", a.Ic50Count)
	case "min_ki":
		return formatFloat(a.MinKi)
	case "max_ki":
		return formatFloat(a.MaxKi)
	case "min_ic50":
		return formatFloat(a.MinIc50)
	case "max_ic50":
		return formatFloat(a.MaxIc50)
	default:
		return ""
	}
}

// extractCellphonedbField extracts a field from CellphonedbAttr
func extractCellphonedbField(a *pbuf.CellphonedbAttr, field string) string {
	switch field {
	case "partner_a":
		return a.PartnerA
	case "partner_b":
		return a.PartnerB
	case "directionality":
		return a.Directionality
	case "classification":
		return a.Classification
	case "genes_a":
		return strings.Join(a.GenesA, ";")
	case "genes_b":
		return strings.Join(a.GenesB, ";")
	case "receptor_a":
		if a.ReceptorA {
			return "true"
		}
		return "false"
	case "receptor_b":
		if a.ReceptorB {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractOrphanetField extracts a field from OrphanetAttr
func extractOrphanetField(a *pbuf.OrphanetAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "disorder_type":
		return a.DisorderType
	case "definition":
		return a.Definition
	case "gene_count":
		return fmt.Sprintf("%d", a.GeneCount)
	case "phenotype_count":
		return fmt.Sprintf("%d", a.PhenotypeCount)
	case "synonyms":
		return strings.Join(a.Synonyms, ";")
	default:
		return ""
	}
}

// extractSpliceAIField extracts a field from SpliceAIAttr
func extractSpliceAIField(a *pbuf.SpliceAIAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "ref_allele":
		return a.RefAllele
	case "alt_allele":
		return a.AltAllele
	case "effect":
		return a.Effect
	case "score":
		if a.Score == 0 {
			return "0"
		}
		return fmt.Sprintf("%.4f", a.Score)
	case "gene_symbol":
		return a.GeneSymbol
	case "allele_info":
		return a.AlleleInfo
	case "ds_ag":
		return a.DsAg
	case "ds_al":
		return a.DsAl
	case "ds_dg":
		return a.DsDg
	case "ds_dl":
		return a.DsDl
	case "dp_ag":
		return a.DpAg
	case "dp_al":
		return a.DpAl
	case "dp_dg":
		return a.DpDg
	case "dp_dl":
		return a.DpDl
	case "ds_ag_masked":
		return a.DsAgMasked
	case "ds_al_masked":
		return a.DsAlMasked
	case "ds_dg_masked":
		return a.DsDgMasked
	case "ds_dl_masked":
		return a.DsDlMasked
	default:
		return ""
	}
}

// extractMiRDBField extracts a field from MiRDBAttr
func extractMiRDBField(a *pbuf.MiRDBAttr, field string) string {
	switch field {
	case "mirna_id":
		return a.MirnaId
	case "species":
		return a.Species
	case "target_count":
		return fmt.Sprintf("%d", a.TargetCount)
	case "avg_score":
		if a.AvgScore == 0 {
			return "0"
		}
		return fmt.Sprintf("%.2f", a.AvgScore)
	case "max_score":
		if a.MaxScore == 0 {
			return "0"
		}
		return fmt.Sprintf("%.2f", a.MaxScore)
	case "min_score":
		if a.MinScore == 0 {
			return "0"
		}
		return fmt.Sprintf("%.2f", a.MinScore)
	default:
		return ""
	}
}

// extractFantom5PromoterField extracts a field from Fantom5PromoterAttr
func extractFantom5PromoterField(a *pbuf.Fantom5PromoterAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "strand":
		return a.Strand
	case "tpm_average":
		return formatFloat(a.TpmAverage)
	case "tpm_max":
		return formatFloat(a.TpmMax)
	case "samples_expressed":
		return fmt.Sprintf("%d", a.SamplesExpressed)
	case "expression_breadth":
		return a.ExpressionBreadth
	default:
		return ""
	}
}

// extractFantom5EnhancerField extracts a field from Fantom5EnhancerAttr
func extractFantom5EnhancerField(a *pbuf.Fantom5EnhancerAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "tpm_average":
		return formatFloat(a.TpmAverage)
	case "tpm_max":
		return formatFloat(a.TpmMax)
	case "samples_expressed":
		return fmt.Sprintf("%d", a.SamplesExpressed)
	case "associated_genes":
		return strings.Join(a.AssociatedGenes, ";")
	default:
		return ""
	}
}

// extractFantom5GeneField extracts a field from Fantom5GeneAttr
func extractFantom5GeneField(a *pbuf.Fantom5GeneAttr, field string) string {
	switch field {
	case "gene_symbol":
		return a.GeneSymbol
	case "gene_id":
		return a.GeneId
	case "tpm_average":
		return formatFloat(a.TpmAverage)
	case "tpm_max":
		return formatFloat(a.TpmMax)
	case "samples_expressed":
		return fmt.Sprintf("%d", a.SamplesExpressed)
	case "expression_breadth":
		return a.ExpressionBreadth
	default:
		return ""
	}
}

// extractJasparField extracts a field from JasparAttr
func extractJasparField(a *pbuf.JasparAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "collection":
		return a.Collection
	case "class":
		return a.Class
	case "family":
		return a.Family
	case "tax_group":
		return a.TaxGroup
	case "type":
		return a.Type
	case "species":
		return a.Species
	case "version":
		return fmt.Sprintf("%d", a.Version)
	default:
		return ""
	}
}

// extractPangolinField extracts a field from PangolinAttr
func extractPangolinField(a *pbuf.PangolinAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "position":
		return fmt.Sprintf("%d", a.Position)
	case "ref_allele":
		return a.RefAllele
	case "alt_allele":
		return a.AltAllele
	case "gene":
		return a.Gene
	case "effect":
		return a.Effect
	case "score":
		return fmt.Sprintf("%.4f", a.Score)
	case "gain_score":
		return a.GainScore
	case "loss_score":
		return a.LossScore
	case "gain_pos":
		return fmt.Sprintf("%d", a.GainPos)
	case "loss_pos":
		return fmt.Sprintf("%d", a.LossPos)
	default:
		return ""
	}
}

// extractRepeatField extracts a field from RepeatAttr
func extractRepeatField(a *pbuf.RepeatAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "repeat_type":
		return a.RepeatType
	case "repeat_class":
		return a.RepeatClass
	case "repeat_name":
		return a.RepeatName
	case "repeat_family":
		return a.RepeatFamily
	default:
		return ""
	}
}

// extractGnomadGnocchiField extracts a field from GnomadGnocchiAttr
func extractGnomadGnocchiField(a *pbuf.GnomadGnocchiAttr, field string) string {
	switch field {
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "z":
		return a.Z
	case "oe":
		return a.Oe
	case "obs":
		return a.Obs
	case "exp":
		return a.Exp
	case "possible":
		return a.Possible
	default:
		return ""
	}
}

// extractGnomadRmcField extracts a field from GnomadRmcAttr
func extractGnomadRmcField(a *pbuf.GnomadRmcAttr, field string) string {
	switch field {
	case "transcript":
		return a.Transcript
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	case "obs":
		return a.Obs
	case "exp":
		return a.Exp
	case "oe":
		return a.Oe
	case "oe_chisq":
		return a.OeChisq
	case "oe_chisq_p":
		return a.OeChisqP
	case "constrained":
		if a.Constrained {
			return "true"
		}
		return "false"
	case "is_high_coverage":
		if a.IsHighCoverage {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

// extractEncodeCcreField extracts a field from EncodeCcreAttr
func extractEncodeCcreField(a *pbuf.EncodeCcreAttr, field string) string {
	switch field {
	case "ccre_class":
		return a.CcreClass
	case "chromosome":
		return a.Chromosome
	case "start":
		return fmt.Sprintf("%d", a.Start)
	case "end":
		return fmt.Sprintf("%d", a.End)
	default:
		return ""
	}
}

// GetSearchCompactRow creates a pipe-delimited row for search results
// Format: id|dataset|name|xref_count
func GetSearchCompactRow(xref *pbuf.Xref, datasetName string) string {
	if xref == nil {
		return ""
	}

	id := xref.Identifier
	if id == "" {
		id = xref.Keyword
	}

	name := ExtractSourceName(xref)
	xrefCount := fmt.Sprintf("%d", xref.Count)

	return escapePipe(id) + "|" + escapePipe(datasetName) + "|" + escapePipe(name) + "|" + xrefCount
}

// --- GtoPdb / CIViC / intOGen compact field extractors -----------------------

func extractGtopdbField(a *pbuf.GtopdbAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "type":
		return a.Type
	case "family_name":
		return a.FamilyName
	default:
		return ""
	}
}

func extractGtopdbLigandField(a *pbuf.GtopdbLigandAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "type":
		return a.Type
	case "approved":
		if a.Approved {
			return "true"
		}
		return "false"
	case "molecular_weight":
		if a.MolecularWeight == 0 {
			return ""
		}
		return fmt.Sprintf("%g", a.MolecularWeight)
	case "logp":
		if a.Logp == 0 {
			return ""
		}
		return fmt.Sprintf("%g", a.Logp)
	default:
		return ""
	}
}

func extractGtopdbInteractionField(a *pbuf.GtopdbInteractionAttr, field string) string {
	switch field {
	case "target_name":
		return a.TargetName
	case "ligand_name":
		return a.LigandName
	case "type":
		return a.Type
	case "action":
		return a.Action
	case "affinity":
		return a.Affinity
	case "affinity_parameter":
		return a.AffinityParameter
	default:
		return ""
	}
}

func extractCivicField(a *pbuf.CivicGeneAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "feature_type":
		return a.FeatureType
	case "description":
		return a.Description
	default:
		return ""
	}
}

func extractCivicVariantField(a *pbuf.CivicVariantAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "gene":
		return a.Gene
	case "variant_types":
		return strings.Join(a.VariantTypes, ",")
	default:
		return ""
	}
}

func extractCivicEvidenceField(a *pbuf.CivicEvidenceAttr, field string) string {
	switch field {
	case "molecular_profile":
		return a.MolecularProfile
	case "disease":
		return a.Disease
	case "therapies":
		return strings.Join(a.Therapies, ",")
	case "evidence_type":
		return a.EvidenceType
	case "evidence_level":
		return a.EvidenceLevel
	case "significance":
		return a.Significance
	default:
		return ""
	}
}

func extractCivicAssertionField(a *pbuf.CivicAssertionAttr, field string) string {
	switch field {
	case "molecular_profile":
		return a.MolecularProfile
	case "disease":
		return a.Disease
	case "assertion_type":
		return a.AssertionType
	case "amp_category":
		return a.AmpCategory
	case "significance":
		return a.Significance
	default:
		return ""
	}
}

func extractIntogenField(a *pbuf.IntogenAttr, field string) string {
	switch field {
	case "symbol":
		return a.Symbol
	case "role":
		return a.Role
	case "cancer_types":
		return strings.Join(a.CancerTypes, ",")
	default:
		return ""
	}
}

func extractCellosaurusField(a *pbuf.CellosaurusAttr, field string) string {
	switch field {
	case "name":
		return a.Name
	case "category":
		return a.Category
	case "sex":
		return a.Sex
	case "age":
		return a.Age
	case "diseases":
		return strings.Join(a.Diseases, ",")
	case "species":
		return strings.Join(a.Species, ",")
	default:
		return ""
	}
}
