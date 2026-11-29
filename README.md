# Huffman Compressor

Aplicação desktop em **Go + Fyne** para compressão e descompressão de arquivos de qualquer formato utilizando uma implementação própria do algoritmo de **Huffman estático** (em nível de byte) e um formato binário próprio (`.huff`, versão `HUF1`).

Projeto desenvolvido com foco de estudo em estruturas de dados (Min Heap, árvores binárias), manipulação direta de bits (*MSB-first*), serialização binária defensiva, verificação de integridade (`CRC32`) e análise prática da **Entropia de Shannon**.

---

## Funcionalidades

- **Agnóstico a formato:** opera diretamente sobre bytes (`0x00` a `0xFF`), comprimindo texto, imagens, áudio ou binários arbitrários.
- **Streaming com uso constante de memória $O(1)$:** leitura e escrita em blocos de `64 KiB` (`DefaultBufferSize`), sem carregar o arquivo inteiro na RAM.
- **Construção determinística:** `MinHeap` implementado do zero ordenando por `(Freq, Seq)` com inserção em ordem crescente de byte, garantindo árvore idêntica na compressão e na descompressão.
- **Suporte a códigos `> 64` bits:** *fast path* em `uint64` quando `BitLen <= 64` e fallback em slice de bytes empacotado *MSB-first* para árvores muito profundas.
- **Integridade e escrita atômica:**
  - Validação de cabeçalho contra Magic inválido, soma de frequências inconsistente, *integer overflow*, símbolos duplicados/fora de ordem e *path traversal* (`../`, separadores, bytes nulos).
  - Gravação em arquivo temporário no diretório de destino, verificação de `CRC32` (IEEE) e `os.Rename` atômico apenas após validação (removendo o temporário em caso de erro).
  - Bloqueio contra sobrescrita do arquivo de origem e diálogo de confirmação quando o arquivo de destino já existe.
- **Interface Gráfica (Fyne v2):**
  - Execução assíncrona em *goroutine* com atualização segura via `fyne.Do` e *throttling* da barra de progresso.
  - Barra de ações que alterna para a barra de progresso durante a execução e destaque automático da ação recomendada ao detectar um `.huff`.
  - **Dashboard de Métricas:** redução percentual, entropia de Shannon (`bits/byte`), tamanho original vs. comprimido, barra proporcional, velocidade (`MiB/s`) e comparação entre limite teórico mínimo e tamanho real (*overhead*).
  - **Tabela de Símbolos virtualizada (`widget.Table`):** exibe byte (`hex` e caractere), frequência (`%`), comprimento em bits e código binário (incluindo `"0 (implícito)"` para símbolo único), ordenável por frequência (`↓`/`↑`) ou byte (`00→FF`).

---

## Estrutura do Projeto

```text
HuffmanCompression/
├── main.go                       # Ponto de entrada da aplicação Fyne e embed do ícone
├── go.mod / go.sum               # Dependências (Go 1.26.2 + fyne.io/fyne/v2 v2.8.3)
├── Icon.png / Icon.ico           # Ícone da janela (runtime) e do executável Windows
├── app.rc                        # Script de recurso Windows para o ícone
├── rsrc_windows_amd64.syso       # Recurso COFF compilado para embutir ícone no .exe
├── docs/
│   ├── SPEC.md                   # Especificação completa do projeto
│   └── DEV_GUIDE.md              # Roteiro incremental por fases
├── internal/
│   └── huffman/                  # Núcleo puro de compressão (sem dependência de GUI)
│       ├── freq.go               # Contagem em [256]uint64, tamanho e CRC32 em streaming
│       ├── entropy.go            # Entropia de Shannon e limite teórico mínimo
│       ├── heap.go               # MinHeap determinístico por (Freq, Seq)
│       ├── tree.go               # Construção determinística da árvore de Huffman
│       ├── codes.go              # Geração de códigos (fast path uint64 + slice > 64 bits)
│       ├── bitio.go              # BitWriter (acumulador 64 bits MSB-first) e BitReader
│       ├── format.go             # Serialização, leitura e validação defensiva HUF1
│       ├── encoder.go            # EncodeStream e EncodeFile (2 passagens + escrita atômica)
│       ├── decoder.go            # InspectFile, DecodeStream e DecodeFile (CRC32 + rename)
│       └── tests/                # Testes unitários, round-trip, corrupção e fuzzing
│           ├── freq_test.go
│           ├── heap_test.go
│           ├── tree_test.go
│           ├── bitio_test.go
│           ├── format_test.go
│           ├── codec_test.go
│           └── fuzz_test.go
└── ui/                           # Camada de interface gráfica Fyne
    ├── app.go                    # Janela principal, seleção, confirmações e assincronismo
    ├── metrics.go                # Dashboard de KPIs, barra proporcional e detalhes
    └── table.go                  # Tabela virtualizada e ordenável de símbolos/códigos
```

---

## Formato `.huff` (`HUF1`)

Todos os inteiros multi-byte do cabeçalho usam **little-endian**, as frequências usam **`uvarint`** (`binary.AppendUvarint`) e o fluxo comprimido usa bits **MSB-first** com *zero-padding* no último byte.

| Campo | Tipo | Descrição |
| --- | --- | --- |
| Magic Number | `4 bytes` | Assinatura fixa `HUF1` |
| Original Size | `uint64` | Tamanho original do arquivo em bytes |
| Filename Length | `uint16` | Tamanho em bytes do nome original |
| Filename | `UTF-8` | Nome base original (sem diretórios, validado contra *path traversal*) |
| Checksum | `uint32` | `CRC32` (IEEE) dos dados originais |
| Symbol Count | `uint16` | Quantidade de símbolos presentes (`0` a `256`) |
| Frequency Table | variável | Apenas símbolos presentes em ordem crescente: `byte` + frequência (`uvarint`) |
| Compressed Data | variável | Códigos Huffman empacotados *MSB-first* até completar `Original Size` bytes |

**Casos especiais tratados:**
- **Arquivo vazio (`OriginalSize == 0`):** `SymbolCount = 0`, sem dados comprimidos.
- **Símbolo único (`SymbolCount == 1`):** código implícito de `0` bits e nenhum *payload* gravado; o decoder repete o símbolo `OriginalSize` vezes.

---

## Como Executar e Compilar

### Pré-requisitos

- **Go** `1.26` ou superior
- **Compilador C (`cgo`)** exigido pelo Fyne:
  - **Windows:** GCC 64-bit via [MSYS2 UCRT64](https://www.msys2.org/) (`mingw-w64-ucrt-x86_64-gcc`) no `PATH`.
  - **Linux:** pacotes de desenvolvimento X11/OpenGL (`libgl1-mesa-dev`, `xorg-dev`).
  - **macOS:** Xcode Command Line Tools.

### Rodar em desenvolvimento

```powershell
go run .
```

### Gerar executável (Windows)

O repositório já inclui `rsrc_windows_amd64.syso` para embutir o ícone no `.exe`. Para compilar sem abrir janela de console em segundo plano:

```powershell
go build -ldflags="-H windowsgui" -o huffcompressor.exe .
```

---

## Testes e Fuzzing

Todos os testes do núcleo ficam em `internal/huffman/tests/` e rodam sem depender de janela gráfica:

```powershell
# Suíte unitária, round-trip e validação de arquivos corrompidos
go test -v ./internal/huffman/...

# Verificação com detector de race conditions
go test -race ./internal/huffman/...

# Fuzzing nativo (round-trip e resistência a entradas arbitrárias/corrompidas)
go test -fuzz=FuzzRoundTrip ./internal/huffman/tests -fuzztime=10s
go test -fuzz=FuzzDecode ./internal/huffman/tests -fuzztime=10s
```

---

## Documentação Adicional

- [Especificação do Projeto (`docs/SPEC.md`)](docs/SPEC.md)
- [Guia de Desenvolvimento (`docs/DEV_GUIDE.md`)](docs/DEV_GUIDE.md)
