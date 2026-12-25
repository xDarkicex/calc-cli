# Third-Party Notices

`calc` is licensed under `GPL-3.0-or-later` (see `LICENSE`). It links against
the following third-party libraries. No third-party source code is vendored in
this repository; the copies below are license texts only.

## Directly used

### libqalculate

- **Version tested:** 5.13.1
- **License:** `GPL-2.0-or-later`
- **Copyright:** 2003-2007, 2008, 2016-2024 Hanna Knutsson
- **Source:** https://github.com/Qalculate/libqalculate/tree/v5.13.1
- **License text:** `LICENSES/GPL-2.0.txt`

`calc` includes and links against libqalculate headers and the shared library
through the C ABI trampoline in `calc/calc_shim.cc`. libqalculate's source
headers state "either version 2 of the License, or (at your option) any later
version"; the bundled `COPYING` file is the GPL version 2 text.

### MPFR

- **Version tested:** 4.2.2
- **License:** `LGPL-3.0-or-later`
- **Copyright:** INRIA, LORIA, and contributors
- **Source:** https://www.mpfr.org/
- **License text:** `LICENSES/LGPL-3.0.txt` and `LICENSE` (GPL-3.0)

MPFR is linked dynamically by libqalculate and directly by the test/build
configuration. It is not bundled with this repository.

### GMP

- **Version tested:** 6.3.0
- **License:** `LGPL-3.0-or-later OR GPL-2.0-or-later`
- **Copyright:** Free Software Foundation, Inc. and contributors
- **Source:** https://gmplib.org/
- **License text:** `LICENSES/LGPL-3.0.txt` and `LICENSES/GPL-2.0.txt`

GMP is linked dynamically by MPFR/libqalculate and directly by the test/build
configuration. It is not bundled with this repository.

## Transitive runtime dependencies

The installed libqalculate shared library may link against the following
libraries supplied by the operating system or Homebrew:

| Library | License | Source |
| --- | --- | --- |
| GNU libintl (`gettext`) | `LGPL-2.1-or-later` | https://www.gnu.org/software/gettext/ |
| libxml2 | `MIT` | https://gitlab.gnome.org/GNOME/libxml2 |
| libcurl | `curl` | https://curl.se/ |
| libc++ | `Apache-2.0 WITH LLVM-exception` | https://libcxx.llvm.org/ |

These libraries are not vendored here. Their license notices are provided by
the operating system or Homebrew packages that supply them.

## Publishing binaries

The source tree is enough to satisfy the license for `calc`'s own code. If you
publish prebuilt binaries (for example GitHub Release assets), also:

1. Include `LICENSE`, `LICENSES/GPL-2.0.txt`, and `LICENSES/LGPL-3.0.txt`.
2. Provide the Corresponding Source for the exact libqalculate version linked.
   Unmodified upstream release tarballs, or a durable link to the exact tag
   (for example the `v5.13.1` tag above) plus the build scripts in this
   repository, are the simplest approach.
3. Provide the source or relink information required for the dynamically
   linked LGPL libraries (MPFR/GMP): keep them dynamically linked, identify
   the versions, and link to their upstream source and license texts.
4. Do not add license terms that restrict recipients' GPL/LGPL rights.

This notice is informational, not legal advice. If you change the linked
library versions or add dependencies, update this file and the corresponding
license texts.
