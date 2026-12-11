# Dataset Reference

Biobtree integrates **82 datasets** across major biological domains. Each dataset has detailed documentation including storage model, use cases, and query examples.

---

## Genomics & Genes {#genomics}

Genes, transcripts, variants, and genomic coordinates.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| ensembl | Ensembl genomes (main + bacteria, fungi, metazoa, plants, protists) | [README](ensembl.md) |
| hgnc | HUGO Gene Nomenclature Committee | [README](hgnc.md) |
| entrez | NCBI Entrez Gene | [README](entrez.md) |
| refseq | NCBI Reference Sequences | [README](refseq.md) |
| dbsnp | NCBI dbSNP variants | [README](dbsnp.md) |
| encode_ccre | ENCODE cis-Regulatory Elements | [README](encode_ccre.md) |

---

## Proteins & Structure {#proteins}

Protein sequences, structures, domains, and features.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| uniprot | UniProt protein sequences and annotations | [README](uniprot.md) |
| uniparc | UniProt Archive (sequence clusters) | [README](uniparc.md) |
| uniref50 | UniRef 50% identity clusters | [README](uniref50.md) |
| uniref90 | UniRef 90% identity clusters | [README](uniref90.md) |
| uniref100 | UniRef 100% identity clusters | [README](uniref100.md) |
| alphafold | AlphaFold predicted structures | [README](alphafold.md) |
| alphamissense | AlphaMissense pathogenicity predictions | [README](alphamissense.md) |
| alphamissense_transcript | Transcript-level pathogenicity | [README](alphamissense_transcript.md) |
| conservation | Per-position evolutionary conservation (phyloP / GERP / phastCons), keyed chr:pos; UCSC+GERP primary sources | [README](conservation.md) |
| revel | REVEL ensemble missense pathogenicity (0–1), keyed chr:pos:ref:alt; ClinGen PP3/BP4 calibrated | [README](revel.md) |
| cadd | CADD genome-wide deleteriousness (PHRED C-score), keyed chr:pos:ref:alt; own ~350G federation, direct-lookup | [README](cadd.md) |
| jaspar_tfbs | JASPAR TF binding-site motif features (Ensembl Regulatory Build), interval-queryable by variant position; TF→hgnc | [README](jaspar_tfbs.md) |
| chip_atlas_tfbs | ChIP-Atlas experimentally called TF target genes (TSS ±1 kb, all genomes); TF→hgnc/entrez | [README](chip_atlas_tfbs.md) |
| gtex | GTEx v10 cis-QTL (eQTL + sQTL) per-variant tissue associations, keyed chr:pos:ref:alt; variant→ensembl gene | [README](gtex.md) |
| saprot | SaProt structure-aware protein-LM variant effect (LLR), keyed uniprot:protein_variant; unsupervised, in-house/export-clean | [README](saprot.md) |
| esm1b | ESM1b protein-LM variant effect (LLR), keyed uniprot:protein_variant — DEACTIVATED (superseded by SaProt) | [README](esm1b.md) |
| mavedb | MaveDB experimental functional-assay scores (deep mutational scanning; ACMG PS3/BS3) | [README](mavedb.md) |
| pdb | Protein Data Bank structures | [README](pdb.md) |
| interpro | Protein domains and families | [README](interpro.md) |
| esm2_similarity | ESM2 embedding-based protein similarity | [README](esm2_similarity.md) |
| diamond_similarity | DIAMOND sequence-based protein similarity | [README](diamond_similarity.md) |
| jaspar | TF binding profiles (PFMs/PWMs) | [README](jaspar.md) |
| antibody | Antibody sequences | [README](antibody.md) |

---

## Chemistry & Drugs {#chemistry}

Chemical compounds, drugs, binding affinity, and metabolism.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| chembl | ChEMBL drug discovery database | [README](chembl.md) |
| chebi | Chemical Entities of Biological Interest | [README](chebi.md) |
| pubchem | PubChem chemical compounds | [README](pubchem.md) |
| pubchem_activity | PubChem bioactivity data | [README](pubchem_activity.md) |
| hmdb | Human Metabolome Database | [README](hmdb.md) |
| bindingdb | Binding affinity measurements | [README](bindingdb.md) |
| gtopdb | Guide to Pharmacology targets & ligands | [README](gtopdb.md) |
| drugcentral | DrugCentral approved drugs (drug→target/MOA, FDA/EMA/PMDA approval) | [README](drugcentral.md) |
| swisslipids | SwissLipids lipid structures | [README](swisslipids.md) |
| lipidmaps | LIPID MAPS lipid classification | [README](lipidmaps.md) |
| rhea | Rhea biochemical reactions | [README](rhea.md) |
| brenda | BRENDA enzyme database | [README](brenda.md) |
| patent | SureChEMBL patent compounds | [README](patent.md) |

---

## Pathways & Interactions {#pathways}

Biological pathways, protein-protein interactions, signaling networks.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| reactome | Reactome pathways | [README](reactome.md) |
| wikipathways | WikiPathways community pathways (18 species; WPID→hgnc/entrez) | [README](wikipathways.md) |
| dbvar | dbVar clinical structural variants (GRCh38 nssv; interval-queryable, ClinVar/disease links) | [README](dbvar.md) |
| gnomad_sv | gnomAD v4.1 structural variants (population AF, PREDICTED_* gene links; gnomad federation) | [README](gnomad_sv.md) |
| signor | SIGNOR causal signaling networks | [README](signor.md) |
| intact | IntAct protein interactions | [README](intact.md) |
| string | STRING protein networks | [README](string.md) |
| biogrid | BioGRID genetic interactions | [README](biogrid.md) |
| collectri | CollecTRI TF-target regulation | [README](collectri.md) |
| cellphonedb | CellPhoneDB ligand-receptor | [README](cellphonedb.md) |
| corum | CORUM protein complexes | [README](corum.md) |
| ncrna_interaction | Experimental ncRNA-protein/RNA interactions (NPInter) | [README](ncrna_interaction.md) |

---

## Disease & Phenotype {#disease}

Disease associations, clinical variants, rare diseases.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| clinvar | ClinVar clinical variants | [README](clinvar.md) |
| mondo | MONDO disease ontology | [README](mondo.md) |
| hpo | Human Phenotype Ontology | [README](hpo.md) |
| orphanet | Orphanet rare diseases | [README](orphanet.md) |
| gwas | GWAS Catalog associations | [README](gwas.md) |
| gwas_study | GWAS Catalog studies | [README](gwas_study.md) |
| gencc | Gene-disease validity curations | [README](gencc.md) |
| clingen_gene_validity | ClinGen gene-disease validity (evidence tier) | [README](clingen_gene_validity.md) |
| clingen_dosage | ClinGen dosage sensitivity (haploinsufficiency) | [README](clingen_dosage.md) |
| clingen_variant | ClinGen variant pathogenicity (VCEP ACMG) | [README](clingen_variant.md) |
| civic | CIViC somatic cancer variant interpretation | [README](civic.md) |
| intogen | intOGen cancer driver genes | [README](intogen.md) |
| cellosaurus | Cellosaurus cell lines | [README](cellosaurus.md) |
| generif | NCBI GeneRIF cited functional claims | [README](generif.md) |
| depmap | DepMap CRISPR gene essentiality | [README](depmap.md) |
| depmap_dependency | DepMap per-cell-line dependencies | [README](depmap_dependency.md) |
| gnomad_constraint | gnomAD gene-level constraint (pLI/LOEUF/mis_z) | [README](gnomad_constraint.md) |
| gnomad_rmc | gnomAD v4.1.1 regional missense constraint (sub-genic O/E; ClinGen-calibrated) | [README](gnomad_rmc.md) |
| gnomad_gnocchi | gnomAD non-coding constraint (Gnocchi 1kb-window Z-score; intronic/UTR/intergenic) | [README](gnomad_gnocchi.md) |
| repeat | Genomic repeats / low-complexity / segmental dups (UCSC: Dfam RepeatMasker, TRF, segdups) | [README](repeat.md) |
| pangolin | Pangolin precomputed splice scores (independent of SpliceAI; coding SNVs) | [README](pangolin.md) |
| gnomad_variant | gnomAD v4 per-variant, per-ancestry allele frequencies (AF/grpmax/FAF) | [README](gnomad_variant.md) |
| clinical_trials | ClinicalTrials.gov | [README](clinical_trials.md) |
| pharmgkb | PharmGKB pharmacogenomics | [README](pharmgkb.md) |
| ncrna_disease | Curated ncRNA-disease associations (LncRNADisease + HMDD) | [README](ncrna_disease.md) |
| ncrna_drug | ncRNA drug-resistance / drug-target (ncRNADrug) | [README](ncrna_drug.md) |
| alliance_disease | Cross-species + human gene-disease curation (Alliance of Genome Resources) | [README](alliance_disease.md) |
| alliance_phenotype | Model-organism gene-phenotype curation (Alliance of Genome Resources; MP/WBPhenotype/XPO) | [README](alliance_phenotype.md) |
| panelapp | Clinical gene panels with traffic-light confidence (Genomics England PanelApp); master panel + per-gene child | [README](panelapp.md) |
| wikidata_symptom | Common-disease symptoms/signs from Wikidata P780 (CC0), gated to Mondo/DOID; complements HPO's rare-disease-skewed phenotypes | [README](wikidata_symptom.md) |

---

## Ontologies {#ontologies}

Controlled vocabularies and hierarchical classifications.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| go | Gene Ontology (BP, MF, CC) | [README](go.md) |
| efo | Experimental Factor Ontology | [README](efo.md) |
| eco | Evidence & Conclusion Ontology | [README](eco.md) |
| uberon | UBERON anatomy ontology | [README](uberon.md) |
| cl | Cell Ontology | [README](cl.md) |
| doid | Human Disease Ontology | [README](doid.md) |
| upheno | uPheno cross-species phenotype hub | [README](upheno.md) |
| mp | Mammalian Phenotype Ontology (mouse/rat) | [README](mp.md) |
| zp | Zebrafish Phenotype Ontology | [README](zp.md) |
| xpo | Xenopus Phenotype Ontology | [README](xpo.md) |
| wbphenotype | C. elegans Phenotype Ontology | [README](wbphenotype.md) |
| fypo | Fission Yeast Phenotype Ontology | [README](fypo.md) |
| mesh | MeSH medical subject headings | [README](mesh.md) |
| bao | BioAssay Ontology | [README](bao.md) |
| oba | Ontology of Biological Attributes | [README](oba.md) |
| obi | Ontology for Biomedical Investigations | [README](obi.md) |
| pato | Phenotype And Trait Ontology | [README](pato.md) |
| xco | Experimental Conditions Ontology | [README](xco.md) |

---

## Expression & Single-Cell {#expression}

Gene expression, tissue specificity, single-cell data.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| bgee | Bgee gene expression | [README](bgee.md) |
| cellxgene | CELLxGENE Census single-cell | [README](cellxgene.md) |
| scxa | Single Cell Expression Atlas | [README](scxa.md) |
| fantom5 | FANTOM5 CAGE expression | [README](fantom5.md) |
| mirdb | miRDB microRNA targets (miRNA→RefSeq; gene→miRNA via hgnc/entrez) | [README](mirdb.md) |
| rnacentral | RNACentral non-coding RNAs | [README](rnacentral.md) |

---

## Taxonomy & Other {#other}

Taxonomy, toxicogenomics, gene sets, and specialized datasets.

| Dataset | Description | Documentation |
|---------|-------------|---------------|
| taxonomy | NCBI Taxonomy | [README](taxonomy.md) |
| ctd | CTD toxicogenomics | [README](ctd.md) |
| faers | FAERS drug adverse-event summary, one per drug (openFDA) | [README](faers.md) |
| faers_reaction | FAERS per-(drug,reaction) detail, child of faers (openFDA) | [README](faers.md) |
| msigdb | MSigDB gene sets | [README](msigdb.md) |
| goa | GOA human GO annotations: GO term entries with human gene sets (GO-native enrichment) | [README](goa.md) |
| alphamissense_aa | AlphaMissense protein-centric view, keyed `uniprot:protein_variant` | [README](alphamissense.md#protein-centric-view-alphamissense_aa-id-829) |
| refseq_exon | Human RefSeq exon coordinates per transcript (GRCh38 GFF) | [README](refseq_exon.md) |
| icd10cm | ICD-10-CM diagnosis codes (public domain), with MONDO/Orphanet disease links | [README](icd10cm.md) |
| icd9 | ICD-9-CM diagnosis codes (frozen 2014) + 2018 GEM crosswalk to ICD-10-CM | [README](icd9.md) |

---

## Dataset Connectivity (EDGES)

Each dataset connects to others via cross-references. Key connections:

```
ensembl: uniprot, go, transcript, exon, ortholog, paralog, hgnc, entrez, refseq, bgee, gwas, gencc
uniprot: ensembl, alphafold, interpro, pdb, go, reactome, chembl_target, string, intact, biogrid
chembl_molecule: mesh, chembl_target, pubchem, chebi, clinical_trials
clinvar: hgnc, mondo, hpo, dbsnp, orphanet
mondo: doid, hpo, uberon, orphanet, mim, wikidata_symptom
doid: mondo (bridge), wikidata_symptom
go: ensembl, uniprot, reactome, msigdb, interpro
gtopdb: uniprot, hgnc, gtopdb_ligand, gtopdb_interaction
gtopdb_ligand: pubchem, chebi, chembl_molecule, gtopdb_interaction
drugcentral: uniprot, hgnc (+ chembl_molecule/pubchem via InChIKey keyword)
```

See [Edge Reference](../api/edge-reference.md) for complete connectivity map.

---

## Build Recipes

### Full Production Build

```bash
./bb.sh                       # Update all datasets
./bb.sh --generate            # Build database
./bb.sh --activate            # Activate new version
```

### Selective Updates

```bash
# Update specific datasets only
./bb.sh --only chembl,uniprot,pdb

# Resume from a dataset
./bb.sh --from pubchem
```

### Development/Testing

```bash
# Build test database with limited data
biobtree -d "uniprot,chembl,ensembl" test
```
