## [ai@0.2.0] - 2026-12-22

### 🚀 Features

- *(ai)* Select auto-embeddings provider and dimensions (#5486)
- *(ai)* Add gemini embeddings (#5487)
- *(ai)* Add openai-compatible embeddings (#5491)
- *(ai)* Record model usage and tool results per agent turn (#5576)
- *(ai)* Budget model input per agent (#5577)
- *(ai)* Let agents recall messages from the current session (#5581)
- *(ai)* Compact earlier turns and stream context estimates (#5582)
- *(ai)* Cache compacted history and page session messages (#5583)
- *(ai)* Persist context estimates per model request (#5591)
- *(ai)* Let agents inspect selected GraphQL operations and types (#5606)
- *(ai)* Search GraphQL schemas by name and description (#5627)


### ⚙️ Miscellaneous Tasks

- *(nixos)* Bump nixpkgs and go mod (#5602)

## [ai@0.1.0] - 2026-12-09

### 🚀 Features

- *(ai)* Added service (#4897)
- *(ai)* Remove assistants and filestores (#4898)
- *(ai)* Change schema from graphite to ai (#4900)
- *(ai)* Remove license requirement (#4901)
- *(ai)* Replace graphite references with ai (#4902)
- *(ai)* Generalize providers (#4913)
- *(ai)* Implement provider_type openai_responses (#4922)
- *(ai)* Use pgmigrate to support downing migrations (#5265)


### ⚙️ Miscellaneous Tasks

- *(nixops)* Bump Go to 1.27 (#4887)
- *(ci)* Update dependencies due to CVEs (#5307)
- *(ai)* Bootstrap the first service release (#5547)

