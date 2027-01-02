# Python Manual Index

This domain covers Python environments and tooling on Linux, macOS, and Windows (CPython 3.11–3.15; Python 3.15 is the current stable line as of early 2027): installing and switching interpreters (system packages, pyenv, uv, conda/Miniforge, mise, and the Python install manager on Windows), virtual environments (venv, virtualenv, uv, Poetry, conda), package management with pip, pipx, and uv, import/PATH/encoding errors, TLS certificate trust and corporate proxies, wheels and C extension builds, packaging and reproducible environments, Jupyter kernels, and profiling.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [install-and-switch-python](./install-and-switch-python.md) | Install and Switch Python Versions | `python: command not found`, wrong version for a project, `python` vs `python3` mismatch, pyenv/uv/conda/mise switching does not take effect, Windows `py list` / Microsoft Store alias, 切换 Python 版本不生效 |
| [virtual-environments](./virtual-environments.md) | Virtual Environments: venv, uv, Poetry, and Conda | Create, activate, rebuild, or remove a virtual environment; `ensurepip is not available`; packages installed into the wrong environment; IDE/Jupyter uses system Python; moved or broken `.venv`; Poetry `env activate`; conda `activate` not initialized |
| [pip-pipx-uv-packages](./pip-pipx-uv-packages.md) | pip, pipx, and uv Package Management | `error: externally-managed-environment`, `Permission denied` on install, dependency resolution conflicts (`ResolutionImpossible`), slow or failing installs, mirrors/indexes, `pipx` / `uv tool` for CLI apps, pip and uv caches |
| [import-path-and-errors](./import-path-and-errors.md) | Import Errors, sys.path, Encoding, and Locale | `ModuleNotFoundError`, `ImportError`, circular imports, module shadowing, `PYTHONPATH` / `python -m`, `UnicodeDecodeError`, `UnicodeEncodeError`, `locale.Error`, `LookupError: unknown encoding`, Python 3.15 UTF-8 default |
| [ssl-certificates-and-network](./ssl-certificates-and-network.md) | SSL Certificates, Proxies, and Network Trust | `[SSL: CERTIFICATE_VERIFY_FAILED]`, `SSLError`, `self-signed certificate in certificate chain`, corporate proxy/TLS inspection, private CA bundle, macOS `Install Certificates.command`, pip/uv/requests/conda trust settings |
| [wheels-and-c-extensions](./wheels-and-c-extensions.md) | Wheels, C Extensions, and Build Tools | `Failed building wheel for ...`, `Python.h: No such file or directory`, `command 'gcc' failed`, `Microsoft Visual C++ 14.0 or greater is required`, `No matching distribution found`, compiling from sdist, manylinux/musllinux/arm64 issues |
| [packaging-reproducible-environments](./packaging-reproducible-environments.md) | Packaging and Reproducible Python Environments | `pyproject.toml`, build sdist/wheel, publish to TestPyPI/PyPI, lockfiles (`uv.lock`, `poetry.lock`, pip-tools, conda-lock), `pip freeze` problems, CI/Docker reproducibility, version drift, twine/uv publish errors |
| [jupyter-kernels-and-profiling](./jupyter-kernels-and-profiling.md) | Jupyter Kernels, Profiling, and Performance | `NoSuchKernel`, notebook imports fail despite terminal install, kernel dies, register/remove kernelspecs, slow scripts or services, cProfile/Tachyon/py-spy/tracemalloc/memray/timeit, memory growth, 内核找不到, 性能分析 |

## Symptoms and keywords

### Installing Python and switching versions

- `python: command not found`, `python3: command not found`, `Command 'python' not found`, `py: command not found`, `where python` empty
- `python --version` wrong version, `python3` and `python` differ, `which -a python python3`, `sys.executable`, `sys.prefix` vs `sys.base_prefix`
- pyenv, `pyenv install`, `pyenv global`, `pyenv local`, `pyenv init --install`, `eval "$(pyenv init - bash)"`, `pyenv versions`, `pyenv which python`, `.python-version`, `pyenv: python: command not found`, build failed missing OpenSSL/zlib/readline
- uv, `uv python install 3.15`, `uv python install --default`, `uv python list`, `uv python pin`, `uv python update-shell`, `uv python dir`, `uv python uninstall`, `UV_PYTHON_PREFERENCE`, managed Python not on PATH
- conda / mamba / Miniforge, `conda create -n`, `conda activate`, `conda init`, `conda info --envs`, `auto_activate_base`, `Your shell has not been properly configured`
- mise, asdf, `.tool-versions`, `mise use -g python@3.15`, `mise use python@3.12`, `mise.toml`
- Windows Python install manager, `py install 3.15`, `py list`, `py list --online`, `py uninstall 3.15`, `py -V:3.15`, `PYTHON_MANAGER_DEFAULT`, Microsoft Store python alias, App execution aliases, `py -0p`
- macOS Homebrew `python@3.14`, keg-only, `/usr/bin/python3` Xcode Command Line Tools, python.org framework build, `Install Certificates.command`
- Linux `apt install python3 python3-venv python3-pip`, `dnf install python3-devel`, `pacman -S python`, deadsnakes PPA, `/usr/lib/python3/dist-packages`
- 安装 Python, 切换 Python 版本, 多版本共存, 环境变量 PATH, 系统 Python 不要卸载, 虚拟环境

### Virtual environments

- `python -m venv .venv`, `ensurepip is not available`, `The virtual environment was not created successfully`, `No module named venv`, `python3-venv`, `python3-full`, `python3.12-venv`
- `source .venv/bin/activate`, `.venv\Scripts\Activate.ps1`, `Activate.bat`, `deactivate`, `VIRTUAL_ENV`, `pyvenv.cfg`, `include-system-site-packages`
- `--system-site-packages`, `--upgrade`, `--clear`, `--without-pip`, `--prompt`, `--copies`, `--symlinks`, `uv venv --seed`, `uv venv --python 3.12`, `uv venv --clear`, `uv venv --relocatable`
- moved/renamed venv broken, shebang absolute path, base Python upgraded, `venv --upgrade`, rebuild `.venv`, `pip freeze > requirements.lock.txt`
- virtualenv, `virtualenv venv`, `--seeder app-data`, legacy Python versions
- Poetry, `poetry env use python3.12`, `poetry env info --path`, `poetry env list`, `poetry env activate`, `eval $(poetry env activate)`, `poetry shell: command not found`, `poetry-plugin-shell`, `virtualenvs.in-project`
- conda env, `conda env create -f environment.yml`, `conda env remove -n`, `conda env export`, `conda run -n`, `conda shell.bash hook`
- IDE interpreter selection, VS Code Python interpreter, PyCharm interpreter, Jupyter kernel wrong environment
- 虚拟环境, 激活虚拟环境, 虚拟环境不生效, pip 安装到错误环境, 重建虚拟环境

### pip, pipx, uv, package management

- `error: externally-managed-environment`, `This environment is externally managed`, `EXTERNALLY-MANAGED`, PEP 668, `--break-system-packages`, `PIP_BREAK_SYSTEM_PACKAGES`, Debian/Ubuntu apt-managed Python, Homebrew PEP 668
- `Defaulting to user installation because normal site-packages is not writeable`, `[Errno 13] Permission denied`, root-owned site-packages, `--user`, `Can not perform a '--user' install`, `sudo pip`
- `pip: command not found`, `No module named pip`, `python -m ensurepip --upgrade`, `get-pip.py`, `python -m pip` vs `pip`
- `ERROR: Cannot install ... because these package versions have conflicting dependencies`, `ResolutionImpossible`, `The conflict is caused by:`, pip resolver backtracking, `--dry-run`, `pip check`, `pipdeptree`, version conflicts, `Requires-Python`
- `pip install`, `pip uninstall`, `pip list --outdated`, `pip show -f`, `pip freeze`, `pip download`, `pip wheel`, `pip cache dir`, `pip cache info`, `pip cache purge`, `pip config debug`, `pip config list`, `pip config set`, `PIP_INDEX_URL`, `PIP_EXTRA_INDEX_URL`, `PIP_TRUSTED_HOST`, `PIP_NO_INDEX`, `PIP_FIND_LINKS`, `--no-cache-dir`, `--dry-run`, `--constraint`, `-c`, `--no-deps`, `--force-reinstall`, `--ignore-installed`
- mirror / 镜像源, `index-url`, Tsinghua/Aliyun PyPI mirror, `trusted-host`, private index, `--extra-index-url`, dependency confusion
- pipx, `pipx install`, `pipx ensurepath`, `pipx list`, `pipx upgrade`, `pipx inject`, `pipx run`, `pipx uninstall`, `pipx upgrade-all`, isolated CLI apps
- uv, `uv pip install`, `uv pip sync`, `uv pip list`, `uv pip check`, `uv pip freeze`, `uv add`, `uv remove`, `uv sync`, `uv lock`, `uv run`, `uv tool install`, `uv tool list`, `uv tool upgrade --all`, `uvx`, `uv cache dir`, `uv cache prune`, `uv cache clean`, `--default-index`, `--system`, `No virtual environment found`
- 安装包失败, 权限不足, 依赖冲突, 外部管理环境, 换源, 缓存清理

### Imports, PATH, encoding, locale

- `ModuleNotFoundError: No module named '...'`, `ImportError: cannot import name '...' from '...'`, `ImportError: cannot import name 'x' from partially initialized module (most likely due to a circular import)`, `ImportError: attempted relative import with no known parent package`, `'pkg' is not a package`, `ImportError: No module named ...` (legacy)
- `AttributeError: module 'x' has no attribute 'y'`, module shadowing, local file `requests.py`/`json.py`/`email.py`/`test.py`, `__pycache__`, `pkg.py` shadowing `pkg/`
- `sys.path`, `sys.executable`, `sys.prefix`, `PYTHONPATH`, `PYTHONSAFEPATH`, `-P`, `-I`, `-S`, `-E`, `python -m pkg.module`, `python script.py`, editable install `pip install -e .`, `.pth`, `__editable__`, `pip show -f`, distribution name vs import name (`Pillow`/`PIL`, `PyYAML`/`yaml`, `scikit-learn`/`sklearn`, `beautifulsoup4`/`bs4`)
- `UnicodeDecodeError: 'utf-8' codec can't decode byte`, `UnicodeEncodeError: 'ascii' codec can't encode character`, `'gbk' codec can't encode`, `UnicodeEncodeError: 'charmap' codec can't encode`, `LookupError: unknown encoding`, `locale.Error: unsupported locale setting`, `locale.getpreferredencoding`, `locale.getencoding`, `sys.stdout.encoding`, `sys.getfilesystemencoding`, `sys.flags.utf8_mode`
- `PYTHONUTF8=1`, `PYTHONUTF8=0`, `-X utf8`, `PYTHONIOENCODING=utf-8`, `LANG=C.UTF-8`, `LC_ALL`, `locale -a`, `locale-gen`, `chcp 65001`, `encoding='utf-8-sig'`, `encoding='gb18030'`, `encoding='locale'`, BOM `\ufeff`, PEP 686 (Python 3.15 UTF-8 default)
- 模块找不到, 导入失败, 循环导入, 模块名冲突, 中文乱码, 编码错误, 解码失败, locale 报错

### SSL/TLS, certificates, proxies

- `[SSL: CERTIFICATE_VERIFY_FAILED] certificate verify failed: unable to get local issuer certificate`, `self-signed certificate in certificate chain`, `certificate has expired`, `Hostname mismatch`
- `SSLError: HTTPSConnectionPool(host='...', port=443)`, `urllib.error.URLError: <urlopen error [SSL: CERTIFICATE_VERIFY_FAILED]>`, `Could not fetch URL ... There was a problem confirming the ssl certificate`, `WARNING: Retrying ... SSLError`, `InsecureRequestWarning`
- corporate proxy, TLS inspection, Zscaler/Netskope/corporate root CA, mitmproxy, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `--proxy`, `pip config set global.proxy`
- `SSL_CERT_FILE`, `SSL_CERT_DIR`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `PIP_CERT`, `--cert`, `certifi`, `certifi.where()`, `truststore`, `--use-feature=truststore`, `--use-deprecated=legacy-certs`, `ssl.get_default_verify_paths()`
- `Install Certificates.command`, macOS python.org certificate bundle, `/Applications/Python 3.15/`, `update-ca-certificates`, `update-ca-trust`, `security add-trusted-cert`, `Import-Certificate`
- uv `--system-certs`, `UV_SYSTEM_CERTS=1`, `--allow-insecure-host`, `UV_INSECURE_HOST`, conda `ssl_verify`
- `--trusted-host`, `verify=False`, disabling TLS verification (avoid)
- 证书验证失败, 公司代理, HTTPS 证书错误, SSL 报错, 自签名证书, CA 证书

### Wheels, C extensions, build tools

- `Failed building wheel for ...`, `Could not build wheels for ..., which is required to install pyproject.toml-based projects`, `error: subprocess-exited-with-error`, `BackendUnavailable`, `× python setup.py ... did not run successfully`
- `fatal error: Python.h: No such file or directory`, `error: command 'gcc' failed with exit code 1`, `command 'clang' failed`, `command 'cl' failed`, `cannot find -lssl`, `openssl/ssl.h: No such file or directory`, `Package 'libxml-2.0' not found`, `pkg-config`
- `error: Microsoft Visual C++ 14.0 or greater is required`, `Get it with "Microsoft C++ Build Tools"`, Windows Build Tools, Desktop development with C++, Windows SDK
- `error: can't find Rust compiler`, maturin, Cython, numpy build isolation, `--no-build-isolation`, `PIP_NO_BUILD_ISOLATION`, `ModuleNotFoundError: No module named 'setuptools'` during build, `setuptools.build_meta`
- `ERROR: Could not find a version that satisfies the requirement`, `ERROR: No matching distribution found for ...`, `--only-binary=:all:`, `--no-binary=:all:`, `--prefer-binary`, `--only-binary`, `pip debug --verbose`, compatible tags `cp315-cp315-manylinux_2_28_x86_64`, `macosx_11_0_arm64`, `win_amd64`, `musllinux`, `manylinux`, Alpine musl, glibc version, `ldd --version`, Apple Silicon vs Rosetta, arm64 vs x86_64, 32-bit vs 64-bit
- build tools, `build-essential`, `python3-dev`, `python3.14-dev`, `python3-devel`, `xcode-select --install`, `base-devel`, `build-base`, `pkg-config`, `openssl-devel`, `libffi-dev`, `libssl-dev`
- compile OOM, `cc1plus: fatal error: Killed signal terminated program`, `MAKEFLAGS=-j2`, `CMAKE_BUILD_PARALLEL_LEVEL`
- conda-forge prebuilt binaries, `pip wheel`, `--no-index --find-links ./wheels`, offline install, `--ignore-requires-python`
- 编译失败, 缺少编译工具, Python.h 找不到, 没有匹配的发行版, 安装包报错, wheel 构建失败

### Packaging, lockfiles, reproducibility

- `pyproject.toml`, `[build-system]`, `[project]`, `requires-python`, `dependencies`, `optional-dependencies`, `project.scripts`, `dynamic = ["version"]`, PEP 621, hatchling, setuptools, flit_core, pdm-backend, maturin, scikit-build-core, `setup.py` legacy
- `Multiple top-level packages discovered in a flat-layout`, `Unable to determine which files to ship inside the wheel`, src layout, `[tool.setuptools.packages.find]`, `[tool.hatch.build.targets.wheel]`
- `python -m build`, `uv build`, `dist/`, sdist, wheel, `twine check`, `twine upload`, `--repository testpypi`, `uv publish`, `--trusted-publishing`, `InvalidDistribution`, `400 File already exists`, `403`, API token, `~/.pypirc`, `TWINE_PASSWORD`, `UV_PUBLISH_TOKEN`, Trusted Publishing
- lockfiles: `uv.lock`, `uv lock`, `uv lock --check`, `uv sync --locked`, `uv sync --frozen`, `uv export --format requirements.txt`, `uv tree`, `uv add --dev`, dependency groups; `poetry.lock`, `poetry lock`, `poetry install --sync`, `poetry-plugin-export`; `pip-tools`, `pip-compile`, `pip-sync`, `--generate-hashes`; `pip freeze`, `pip install --require-hashes`, hash-checking mode, constraints; `conda env export --from-history`, `conda-lock`
- editable install, `pip install -e .`, PEP 660, package not included in wheel, `ERROR: Directory '.' is not installable. Neither 'setup.py' nor 'pyproject.toml' found.`, `No module named 'pkg'` after install
- CI, Dockerfile, `python:3.15-slim`, `uv sync --frozen --no-dev --no-install-project`, reproducible builds, `SOURCE_DATE_EPOCH`, version drift, works on my machine
- 打包, 发布 PyPI, 依赖锁定, 可复现构建, 版本冲突, pyproject.toml 配置

### Jupyter kernels and profiling

- Jupyter, JupyterLab, Notebook, `pip install jupyterlab`, `python -m jupyter lab`, `jupyter: command not found`, `jupyter --paths`, `jupyter kernelspec list`, `jupyter kernelspec remove`, `NoSuchKernel: No such kernel named python3`, `Kernel died`, `Kernel restarted`, `ipykernel`, `python -m ipykernel install --user --name myenv --display-name "Python (myenv)"`, `--prefix`, `kernel.json`, `~/.local/share/jupyter/kernels`, `~/Library/Jupyter/kernels`, `%APPDATA%\jupyter\kernels`, `nb_conda_kernels`, `%pip install`, `!pip install`
- profiling, performance, slow Python, `python -m profiling.sampling run script.py` (Python 3.15 Tachyon), `profiling.sampling attach <pid>`, `--flamegraph`, `--mode gil`, `--mode cpu`, `--native`, `profiling.tracing`, `cProfile`, `python -m cProfile -o out.prof`, `pstats`, `py-spy top --pid`, `py-spy dump`, `py-spy record`, `scalene`, `line_profiler`, `kernprof`, `memray`, `memray flamegraph`, `tracemalloc`, `-X tracemalloc`, `timeit`, `python -X importtime`, `PYTHONPROFILEIMPORTTIME`, `faulthandler`, `asyncio` debug, GIL contention, memory leak, high RAM, startup time
- 内核找不到, 虚拟环境内核不生效, Jupyter 报错, 性能分析, 程序变慢, 内存泄漏, 火焰图

### Tools, commands, and environment variables quick list

- Commands: `python`, `python3`, `py`, `uv`, `uvx`, `pip`, `pip3`, `pipx`, `pyenv`, `conda`, `mamba`, `poetry`, `virtualenv`, `jupyter`, `twine`, `pip-compile`, `pip-sync`, `memray`, `py-spy`, `scalene`, `kernprof`
- Env vars: `PATH`, `PYTHONPATH`, `PYTHONHOME`, `VIRTUAL_ENV`, `PYTHONUTF8`, `PYTHONIOENCODING`, `PYTHONNOUSERSITE`, `PYTHONSAFEPATH`, `PYTHONDEVMODE`, `PYTHONPROFILEIMPORTTIME`, `PYTHONTRACEMALLOC`, `PYTHONFAULTHANDLER`, `PIP_INDEX_URL`, `PIP_EXTRA_INDEX_URL`, `PIP_TRUSTED_HOST`, `PIP_CERT`, `PIP_REQUIRE_VIRTUALENV`, `PIP_BREAK_SYSTEM_PACKAGES`, `PIP_NO_CACHE_DIR`, `UV_PYTHON`, `UV_SYSTEM_CERTS`, `UV_INDEX_URL`, `UV_DEFAULT_INDEX`, `UV_CACHE_DIR`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `LANG`, `LC_ALL`, `PYENV_ROOT`, `PYTHON_MANAGER_DEFAULT`
- Config files: `pyproject.toml`, `uv.lock`, `poetry.lock`, `requirements.txt`, `requirements.in`, `constraints.txt`, `environment.yml`, `conda-lock.yml`, `.python-version`, `.tool-versions`, `mise.toml`, `.venv/pyvenv.cfg`, `pip.conf`/`pip.ini`, `.condarc`, `.pypirc`, `kernel.json`
