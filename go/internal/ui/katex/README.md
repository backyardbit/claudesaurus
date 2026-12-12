# Native KaTeX

Layout takes a TeX body, display mode, em size in device pixels and a font
advance callback. The Markdown widget supplies Skia advances and paints the
result at the inline baseline. A nil callback uses nominal font metrics for
portable parser tests.

The embedded WOFF2 files, metrics (fontMetricsData), symbols (math-mode
defineSymbol entries) and radical/vector paths come from KaTeX 0.16.47
under the included license. The corpus mixes chat examples, app fixtures
and a subset of KaTeX's test/screenshotter/ss_data.yaml. This is a subset
of KaTeX. Macro expansion, arbitrary styling, complex array rules and
stacked extensible delimiters are incomplete. Parse errors show the source.

From go/ with the repository dependencies, Python Playwright and Chromium
installed, run

    KATEX_ORACLE=run go test -count=1 -tags skia,native -v ./internal/ui/widgets/math

CHROME may point at a particular Chromium executable. The oracle uses
the KaTeX CLI only during this test. It compares outer boxes and RGBA
pixels at 15 CSS px and 2x scale. The separate checked-in golden test
uses the captured origins of the four math regions, so paragraph layout
and wrapping are outside its scope.
