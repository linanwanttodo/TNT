---
title: Jupyter Kernels, Profiling, and Performance
domain: python
tags: [jupyter, ipykernel, kernelspec, notebook, jupyterlab, profiling, cprofile, tachyon, py-spy, tracemalloc, timeit, memory, performance]
symptoms:
  - "ModuleNotFoundError in Jupyter notebook even though the package is installed in the terminal"
  - "NoSuchKernel: No such kernel named python3"
  - "jupyter: command not found"
  - "Kernel died / Kernel restarted"
  - "Jupyter uses system Python instead of my venv or conda env"
  - "jupyter kernelspec list shows an old environment path"
  - "Python code is slow - where is time spent?"
  - "Memory leak or high RAM in a Python service"
  - "Jupyter 内核找不到 / 虚拟环境内核不生效 / Python 性能分析"
risk: low
---

# Jupyter Kernels, Profiling, and Performance

## When to use

Use this page for two runtime tasks: (A) making JupyterLab/Notebook run the right Python environment and repairing broken kernelspecs, and (B) finding where a Python script or service spends CPU time and memory. Track A covers `ipykernel`, kernelspec discovery, and Jupyter server isolation; Track B covers the Python 3.15 `profiling` package (Tachyon sampling and deterministic tracing), `cProfile`, `py-spy`, `tracemalloc`, `memray`, `scalene`, and `timeit`.

## 30-second triage

**Track A — Jupyter kernel:**

1. From a terminal with the target environment activated, check the interpreter and registered kernels:

   ```sh
   python -c 'import sys; print(sys.executable)'
   python -m jupyter kernelspec list
   python -m jupyter --paths
   ```

   Healthy: `kernelspec list` includes a kernel whose path points to the expected environment (or a user kernelspec whose `kernel.json` `argv[0]` is the env's Python). If `python -m jupyter` fails, JupyterLab is not installed in that environment.

2. Inside the notebook, run `import sys; print(sys.executable)`. If it prints `/usr/bin/python3`, a conda base path, or another venv, the notebook is using the wrong kernel. Register the right one in **Safe default**.

**Track B — profiling:**

3. Measure before changing code, choosing the tool by question:

   ```sh
   python -X importtime -c 'import my_app' 2>&1 | tail -15
   python -m timeit -n 5 -r 3 'sum(range(1000))'
   ```

   Startup or import time → `-X importtime`; CPU hot spots → Tachyon/`cProfile`/`py-spy`; memory → `tracemalloc`/`memray`; micro-benchmarks → `timeit`. If a server is slow right now, use sampling (`py-spy` or `profiling.sampling attach`), not `cProfile`.

## Stop the bleeding

- Do not run `pip install` in a notebook cell as a habit: `!pip` invokes whatever `pip` is first on the Jupyter server's `PATH`, often a different environment. Use `%pip install <pkg>` (which targets the current kernel) or install from a terminal with the environment's `python -m pip`.
- Do not delete kernelspec directories by hand while Jupyter is running; list them with `python -m jupyter kernelspec list` and remove with `python -m jupyter kernelspec remove <name>`.
- Do not attach `cProfile` or debuggers to a live production service: tracing overhead can be 2–10x or more and may time out requests. Use low-overhead sampling, capture a short window, then detach.
- Under memory pressure, capture evidence before restarting: a `tracemalloc` snapshot, `memray` output, or `py-spy dump` of stacks. Avoid `kill -9` unless the process is already hung.
- **DANGER**: running `sudo jupyter` or `sudo pip install jupyterlab` creates root-owned files in `~/.local/share/jupyter` and kernelspec directories, which later break kernel registration and notebook saves.
- Delete only generated profiling artifacts (`*.prof`, `*.svg`, `*.bin`, `memray-flamegraph-*.html`); never delete a notebook or environment to "reset" a kernel.

## Root cause and investigation

### Track A — Jupyter kernels

**Architecture and discovery.** A Jupyter frontend talks to a kernel process launched from a kernelspec JSON file. Each kernel is bound to one Python interpreter (`argv[0]` in `kernel.json`) and its environment, so installing a package into `.venv` does nothing for a notebook whose kernel is `/usr/bin/python3`. `python -m jupyter --paths` prints `data` directories. User kernelspecs typically live in `~/.local/share/jupyter/kernels/<name>/kernel.json` (Linux), `~/Library/Jupyter/kernels/<name>/kernel.json` (macOS), and `%APPDATA%\jupyter\kernels\<name>\kernel.json` (Windows), plus system-wide `/usr/local/share/jupyter/kernels` and `/usr/share/jupyter/kernels`. Check `argv[0]` in the path reported by `python -m jupyter kernelspec list --json`; it must exist and point to the intended environment.

**`NoSuchKernel: No such kernel named ...`.** The requested name is not in the paths the running Jupyter server sees. Causes: the notebook references a kernel registered by another user or a deleted environment; Jupyter runs in a container/venv that cannot see `~/.local/share/jupyter`; or the spec was removed. Re-register from the target environment with the exact name the notebook expects, or change the notebook's kernel. Rebuilding `.venv` or deleting a conda env leaves `kernel.json` pointing at a nonexistent interpreter; re-register with the same `--name` and `--display-name` to overwrite the stale spec.

**`jupyter: command not found`.** The `jupyter` console script lives in the environment's `bin` (Windows `Scripts`) directory. Activate the Jupyter environment, call `python -m jupyter lab`, or add the scripts directory to `PATH` (`pipx ensurepath`, `~/.local/bin`). Installing JupyterLab in every project venv duplicates the server; a dedicated Jupyter venv plus per-project kernels is easier to maintain.

**Kernel dies or restarts.** Typical causes: the OOM killer (large arrays/DataFrames), a segfault in a native extension (ABI mismatch between numpy/scipy/torch and Python, missing system libraries like GDAL), a broken kernel spec, or a container memory limit. Check the terminal that launched Jupyter for the last traceback, run `dmesg -T | grep -iE 'killed process|oom'` on Linux, and reproduce imports step by step with the environment's Python in a terminal. Restart the kernel after installing packages (`Kernel → Restart`) because already-imported modules are cached in the process. A notebook cannot import a local package from a parent folder because the kernel's working directory is the notebook's directory: install the project editable into the kernel environment (`python -m pip install -e .`) or start Jupyter from the project root. Environment variables come from the Jupyter server process, not your terminal profile if the server was started by an IDE, systemd, or a remote host.

### Track B — Profiling and performance

**Choose the right profiler.**

| Question | Tool | Overhead |
| --- | --- | --- |
| Where does wall/CPU time go in a script or live process? | Python 3.15 `profiling.sampling` (Tachyon), `py-spy` | Very low (sampling) |
| Exact call counts and deterministic timings | `profiling.tracing`, `cProfile` | Moderate to high |
| Which import makes startup slow? | `python -X importtime` | Low, startup only |
| Memory growth in Python objects | `tracemalloc` | Moderate |
| Native/allocator memory, leak tracking | `memray` | Moderate |
| Line-level CPU/memory/GPU hot spots | `scalene`, `line_profiler` | Low to moderate |
| Micro-benchmarking one expression | `timeit`, `pyperf` | Minimal |

**Python 3.15 `profiling` package (PEP 799).** Python 3.15 ships `profiling.sampling` (Tachyon), a statistical sampler that runs scripts or attaches to a PID, and `profiling.tracing`, a deterministic tracer:

```sh
python -m profiling.sampling run script.py
python -m profiling.sampling run -m mypackage.module
python -m profiling.sampling run --flamegraph script.py
python -m profiling.sampling run -i 50 -d 30 script.py
python -m profiling.sampling attach 1234
python -m profiling.tracing script.py
```

Sampling output is an estimate based on stack samples; use `--mode cpu` to exclude I/O wait, `--mode gil` to inspect GIL contention in threaded code, `--native` to attribute time in C extensions, and `-a` to sample all threads. `attach` works without restarting the process and is suitable for production when the OS permits inspecting the PID. For exact call counts, use `profiling.tracing` or `cProfile`; both record every call and therefore slow the program.

**`cProfile` and `pstats` (Python 3.14 and earlier, or when exact counts matter).**

```sh
python -m cProfile -s cumulative -m my_app | head -30
python -m cProfile -o /tmp/app.prof -m my_app
python -c 'import pstats; pstats.Stats("/tmp/app.prof").strip_dirs().sort_stats("cumulative").print_stats(20)'
```

Read `ncalls`, `tottime` (time in the function itself), and `cumtime` (including callees). Sort by `tottime` for hot functions and by `cumtime` for expensive subtrees. cProfile attributes time at Python call boundaries, inflates Python-level functions relative to C calls, and can distort multithreaded code; confirm findings with a sampling profiler.

**`py-spy` for live processes.** Install with `uv tool install py-spy` or `pipx install py-spy` (a standalone Rust binary):

```sh
py-spy top --pid <pid>
py-spy dump --pid <pid>
py-spy record -o /tmp/profile.svg --pid <pid> --duration 30
py-spy record -o /tmp/profile.svg -- python script.py
```

Sampling from another process requires ptrace permission: same user is usually enough; containers need `--cap-add SYS_PTRACE`; macOS may require `sudo` for processes you do not own. `Operation not permitted` means permissions, not a bug in the target. Use `--nonblocking` for production processes that must not pause, `--subprocesses` to include children, and `--idle` to include threads waiting on I/O.

**Startup and import time.**

```sh
python -X importtime -c 'import my_app' 2>&1 | tail -25
```

`-X importtime` prints a tree with self and cumulative import time to stderr; `-X importtime=2` (or `PYTHONPROFILEIMPORTTIME=1`) also logs already-loaded modules. Move heavy imports (`pandas`, `torch`, `boto3`, large internal modules) inside functions or use lazy imports (PEP 810 in 3.15) where startup latency matters.

**Memory.** `tracemalloc` tracks Python-level allocations only:

```sh
python -X tracemalloc=10 script.py
```

```python
import tracemalloc
tracemalloc.start()
# ... run workload ...
for stat in tracemalloc.take_snapshot().statistics("lineno")[:10]:
    print(stat)
```

For native allocations (numpy buffers, C extensions) use `memray` (`memray run -o /tmp/mem.bin script.py`, `memray summary /tmp/mem.bin`, `memray flamegraph /tmp/mem.bin`). RSS from `resource.getrusage(resource.RUSAGE_SELF).ru_maxrss` is in kilobytes on Linux and bytes on macOS; container memory includes shared libraries and allocator arenas, so Python-level totals will be lower than RSS.

**Benchmarking.** `python -m timeit -s "setup" "statement"` disables garbage collection during timing and repeats runs; use it for micro-benchmarks and `pyperf` or repeated end-to-end runs with medians for real workloads. Never trust a single `time.time()` measurement; warm up caches, pin CPU frequency where possible, and compare identical inputs.

## Solutions

### Safe default

**Track A — register the project environment as a Jupyter kernel:**

```sh
source .venv/bin/activate
python -m pip install ipykernel
python -m ipykernel install --user --name my-project --display-name "Python (my-project)"
python -m jupyter kernelspec list
```

Select "Python (my-project)" in the notebook's kernel picker (top-right in JupyterLab) or update the notebook metadata. Inside the notebook, confirm `import sys; print(sys.executable)` shows the project env. Run `%pip install <pkg>` in a cell or install from a terminal with `.venv/bin/python -m pip install <pkg>`, then restart the kernel.

**Track A — keep Jupyter itself in a dedicated environment:**

```sh
python3 -m venv ~/.venvs/jupyter
~/.venvs/jupyter/bin/python -m pip install --upgrade jupyterlab ipykernel
~/.venvs/jupyter/bin/python -m jupyter lab --no-browser --port 8888
```

Register each project env with `python -m ipykernel install --user --name <name> --display-name "<label>"`; the Jupyter server only launches kernels and does not need the project's packages. For conda, run the same command inside the activated env, or install `nb_conda_kernels` in the Jupyter env to expose conda envs that have `ipykernel`. For a shared server, register with `--prefix=<jupyter-env-prefix>` instead of `--user` so all users see the kernel. Remove a stale kernel with `python -m jupyter kernelspec remove my-old-env`; re-register with the same name after rebuilding an environment so existing notebooks keep working.

**Track B — profile with built-ins first:**

```sh
# Python 3.15+ statistical sampling (recommended default)
python -m profiling.sampling run script.py
python -m profiling.sampling run --flamegraph script.py
python -m profiling.sampling attach <pid>
# Deterministic tracing or Python 3.14 and earlier
python -m cProfile -s cumulative -m my_pkg.cli 2>&1 | head -30
# Import time, memory allocations, micro-benchmark
python -X importtime -c 'import my_app' 2>&1 | tail -20
python -X tracemalloc=10 script.py
python -m timeit -s 'data = list(range(1000))' 'sum(data)'
```

**Track B — inspect a running process and optimize:** install py-spy (`uv tool install py-spy`), then run `py-spy top --pid <pid>`, `py-spy dump --pid <pid>`, or `py-spy record -o /tmp/profile.svg --pid <pid> --duration 30`. Open the SVG or flame graph in a browser and look for wide bars (functions consuming a large share of samples). For native memory, install `memray` (`uv tool install memray`), run `memray run -o /tmp/mem.bin script.py`, then `memray flamegraph /tmp/mem.bin` and `memray summary /tmp/mem.bin`. Change only the top hot spot, re-run the exact same benchmark or profiler command, keep the before/after numbers in the issue or pull request, and run the test suite to prove behavior is unchanged.

### Alternatives and trade-offs

- **Tachyon (`profiling.sampling`) versus `py-spy`**: Tachyon is built into Python 3.15+, needs no installation, supports flame graphs, heatmaps, GIL/GC/native frames, and attaches to PIDs; py-spy works on older Pythons (3.8+), is mature, and offers `--nonblocking`, `--subprocesses`, and `--idle`. Both need ptrace permissions for processes you do not own. Use Tachyon on 3.15+, py-spy on older interpreters or when already installed.
- **Deterministic profilers (`cProfile`, `profiling.tracing`)**: exact call counts and precise Python-level timing; trade-off is high overhead and weak attribution of time inside C extensions. Use for small scripts and call-count verification.
- **Scalene**: line-level CPU, memory, and GPU (NVIDIA) profiling with sampling; produces an HTML report (`scalene script.py`) or terminal output (`scalene --cli script.py`). Good for data-science hot spots; extra install and heavier dependencies.
- **line_profiler**: decorator-based per-line timing (`@profile` with `kernprof -l -v script.py`). Minimal and precise for one function; line-by-line overhead is high.
- **memray versus tracemalloc**: memray tracks native allocations and produces flame graphs; it is Linux/macOS focused. tracemalloc is built in and portable but sees only Python allocations.
- **`timeit`, `pyperf`, and debug modes**: micro-benchmarks versus statistically rigorous suites (`pytest-benchmark` in tests); `faulthandler`, `-X dev`, and `PYTHONASYNCIODEBUG=1` diagnose crashes and slow callbacks but slow execution, so enable them only during investigation.
- **Jupyter layout**: a dedicated Jupyter venv with per-project kernels keeps the server stable across projects; installing JupyterLab inside each project venv is simpler for a single project (`uv run jupyter lab`) but duplicates the server. `nb_conda_kernels` auto-discovers conda envs; a shared JupyterHub uses `--prefix` registration.
- **`%pip` versus `!pip` versus terminal installs**: `%pip` is scoped to the running kernel; `!pip` may target another environment; terminal installs with an explicit `python -m pip` are the most auditable and should be reflected in your lockfile.

## Verify the fix

**Track A:**

```sh
python -m jupyter kernelspec list
```

Inside a notebook cell:

```python
import sys, pkg
print(sys.executable)
print(pkg.__version__)
```

Passing: `sys.executable` is the environment's Python, the package imports at the expected version, and `kernelspec list` shows the kernel you selected. Restart the kernel after installing packages and rerun the cell.

**Track B:** re-run the same profiler or benchmark command used before (`python -m profiling.sampling run script.py`, `py-spy record ...`, or `python -m timeit -s 'data = list(range(1000))' 'sum(data)'`). Passing: the previously dominant function/sample share drops, wall time improves on the same input, the profile no longer shows the old hot path, and the project's tests still pass. For memory fixes, rerun the same workload under `memray` or `tracemalloc` and compare peak allocations and retained growth over repeated iterations. Record the before/after commands and outputs so the improvement is reproducible.

## Rollback and aftercare

- Remove a kernel spec with `python -m jupyter kernelspec remove <name>`; if you overwrote a spec and need it back, re-register from the old environment (or restore the backed-up `kernel.json`) before deleting anything.
- Uninstall profilers with `python -m pip uninstall <tool>` or `uv tool uninstall <tool>`; delete temporary profile outputs (`/tmp/*.prof`, `/tmp/*.svg`, `/tmp/*.bin`, `memray-flamegraph-*.html`). These are generated artifacts, safe to remove after confirming the paths.
- Remove the dedicated Jupyter environment if unused: `rm -rf ~/.venvs/jupyter` (**DANGER**: verify the path and that no server is running from it first).
- Aftercare: document the kernel registration command in the README or devcontainer setup, pin `jupyterlab`/`ipykernel` in the Jupyter environment, keep profiling scripts or commands in the repo docs, strip notebook outputs before committing (`nbstripout` pre-commit), and keep large profiling artifacts out of git.

## Common mistakes

- Running `!pip install` in a notebook and installing into the system or another environment instead of the kernel (`%pip` fixes this).
- Registering a kernel once, then rebuilding or moving the venv; `kernel.json` still points at the old interpreter path.
- Installing `jupyterlab` inside one project's venv and expecting a server launched from another env to see the same kernels and packages.
- Installing a package after the kernel started and expecting it to import without restarting the kernel or reloading the module.
- Running `cProfile` on a long-running production service instead of a sampling profiler; the overhead changes behavior and can cause timeouts.
- Optimizing without a baseline, or timing a single noisy run with `time.time()`.
- Treating `tracemalloc` totals as complete memory usage; C extensions and numpy buffers are invisible to it.
- Ignoring `py-spy` permission errors (`Operation not permitted`) instead of granting ptrace capability in the dev container or running as the same user.
- Committing notebooks with outputs containing tokens, personal data, or large tables; strip outputs and clear secrets before pushing.
- Running `sudo jupyter` and leaving root-owned kernelspec directories in your home directory.

## Official documentation

- [Installing the IPython kernel](https://ipython.readthedocs.io/en/stable/install/kernel_install.html) — registering kernels for virtualenvs and conda envs with `--user`, `--name`, `--display-name`, and `--prefix`.
- [Jupyter: Kernels](https://docs.jupyter.org/en/latest/install/kernels.html) — kernelspec locations and how frontends discover kernels.
- [profiling — Python profilers](https://docs.python.org/3.15/library/profiling.html) — Python 3.15 sampling (Tachyon) and deterministic tracing, quick start, output formats, and attach mode.

## Related pages

- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Install and Switch Python Versions](./install-and-switch-python.md)
- [Debuggers, Profilers, and IDE Diagnostics](../dev/debuggers-profilers-and-ide-diagnostics.md)
