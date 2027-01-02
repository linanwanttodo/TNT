---
title: "Virtual Environments: venv, uv, Poetry, and Conda"
domain: python
tags: [venv, virtualenv, uv, poetry, conda, virtual-environment, activate, pyvenv, ide, environment]
symptoms:
  - "python -m venv .venv fails: ensurepip is not available"
  - "The virtual environment was not created successfully"
  - "ModuleNotFoundError after activating a virtual environment"
  - "pip installs into the wrong environment"
  - "VIRTUAL_ENV is set but python still uses system site-packages"
  - "conda activate: Your shell has not been properly configured"
  - "poetry shell: command not found"
  - "IDE or Jupyter uses the system interpreter instead of .venv"
  - "虚拟环境不生效 / 激活虚拟环境失败 / pip 安装到错误环境"
risk: medium
---

# Virtual Environments: venv, uv, Poetry, and Conda

## When to use

Use this page to create, activate, rebuild, or remove an isolated Python environment, and to fix the classic failure where packages are installed in one interpreter but imported by another. It compares standard-library `venv`, `virtualenv`, `uv venv`, Poetry environments, and conda environments, including the IDE and Jupyter hand-off.

## 30-second triage

1. Ask Python which environment it is actually running in:

   ```sh
   python3 -c 'import sys, os; print(sys.executable); print(sys.prefix); print(sys.base_prefix); print(os.environ.get("VIRTUAL_ENV"))'
   which -a python python3
   ```

   Healthy output inside an activated venv: `sys.executable` is `<project>/.venv/bin/python` (Windows: `.venv\Scripts\python.exe`), `sys.prefix` differs from `sys.base_prefix`, and `VIRTUAL_ENV` matches the environment directory. In conda, `sys.prefix` points into `envs/<name>` and `VIRTUAL_ENV` is usually unset.

2. Confirm which `pip` belongs to it and whether dependencies are consistent:

   ```sh
   python -m pip --version
   python -m pip check
   ```

   Healthy: `pip` is reported from inside the environment's `site-packages` and `pip check` prints `No broken requirements found.`

3. If the interpreter is wrong, inspect the shell and the environment directory:

   ```sh
   type -a python python3
   cat .venv/pyvenv.cfg 2>/dev/null || true
   ```

   If `python` is not the env's interpreter, go to **Root cause and investigation** before installing anything. If the environment does not exist or is broken, go to **Safe default**.

## Stop the bleeding

- Save the dependency list before changing anything. Inside the environment that currently works:

  ```sh
  python -m pip freeze > requirements.before.txt
  ```

  For uv projects, `uv export --format requirements.txt -o requirements.before.txt` preserves the locked set.

- Leave the environment cleanly with `deactivate` (or open a new terminal) instead of deleting a directory that an active shell, Jupyter kernel, debugger, or language server is still using.
- **DANGER**: `rm -rf .venv`, `python -m venv --clear .venv`, and `uv venv --clear` permanently delete the environment directory and anything stored inside it. Confirm `echo "$VIRTUAL_ENV"` and `pwd` first, make sure `.venv/` is in `.gitignore`, and make sure you have a lockfile or `requirements.before.txt` to rebuild from.
- Never run `sudo` inside a virtual environment. It creates root-owned files in the environment and in caches, and the next install fails with permission errors.
- Do not move or rename a virtual environment directory as a fix; create a new one instead.

## Root cause and investigation

**How a venv actually works.** A venv is a directory containing `pyvenv.cfg`, a `bin/` (Windows `Scripts/`), and `lib/pythonX.Y/site-packages`. The `pyvenv.cfg` file records `home` (the base interpreter's directory), `include-system-site-packages`, and the Python version. Activation only prepends the environment's `bin`/`Scripts` directory to `PATH`, sets `VIRTUAL_ENV`, and changes the prompt; it does not make `python` point at the venv if another directory appears earlier on `PATH`.

**Activation did not take effect.** Check the order of `PATH`, clear the shell's command hash, and verify the prompt or variable:

```sh
echo "$PATH" | tr ':' '\n' | head -8
hash -r
type -a python python3
echo "${VIRTUAL_ENV:-<unset>}"
```

Common causes: activating in one terminal while another terminal, IDE terminal, cron job, systemd unit, or Jupyter server keeps the old environment; `source activate` instead of `source .venv/bin/activate`; a shell hook from pyenv/conda/mise placed after activation that overrides `PATH`; or `sudo`, which resets the environment.

**`python -m venv` fails with `ensurepip is not available`.** On Debian/Ubuntu, `venv` is split into a separate package and `ensurepip` is stripped from the base interpreter. Install the package that matches the interpreter's minor version:

```sh
sudo apt update
sudo apt install -y python3-venv python3-full
# If you use a specific minor version, match it:
sudo apt install -y python3.14-venv
```

On minimal containers or distroless images, either install `python3-venv` or create the environment with `uv venv`, which does not require `ensurepip`. Other creation errors: `Permission denied` when creating the env inside a root-owned directory (create it under your project or home directory); `No module named venv` when Python was built without the `venv` module.

**The environment was moved, copied, or its base Python changed.** Console scripts in `bin/` contain absolute shebangs, and `pyvenv.cfg` points at the original base interpreter. Moving the directory usually breaks `pip` and installed scripts. If the base interpreter was upgraded in place within the same minor version, `python -m venv --upgrade .venv` can refresh the environment; across minor versions (3.14 to 3.15) rebuild it, because binary extensions and the `lib/pythonX.Y` path change. `uv venv --relocatable` creates a relocatable environment when you truly need one.

**Wrong packages are visible.** A venv created with `--system-site-packages` (or `include-system-site-packages = true` in `pyvenv.cfg`) sees global packages, which can mask missing dependencies and make imports pass locally but fail in CI. Inspect:

```sh
python -c 'import site, sys; print(site.ENABLE_USER_SITE); print(*sys.path, sep="\n")'
python -m pip show requests | grep -E 'Location|Version'
```

Also check for user-site leakage: `PYTHONNOUSERSITE=1` or `python -I` isolates the interpreter from user packages and `PYTHONPATH` when debugging.

**Poetry environments.** Poetry creates its virtualenv outside the project by default (`~/.cache/pypoetry/virtualenvs/` on Linux, `~/Library/Caches/pypoetry/virtualenvs/` on macOS, `%LOCALAPPDATA%\pypoetry\Cache\virtualenvs\` on Windows) unless `poetry config virtualenvs.in-project true` is set. Useful commands:

```sh
poetry env info
poetry env info --path
poetry env list
poetry env use python3.15
```

Poetry 2 removed the built-in `poetry shell`; use `eval $(poetry env activate)` in bash/zsh (PowerShell: `Invoke-Expression (poetry env activate)`), install `poetry-plugin-shell` if you want the old command, or simply prefix commands with `poetry run` (`poetry run python script.py`). An environment recorded for a removed Python version is recreated by `poetry env use` and `poetry install`.

**uv environments.** `uv venv` creates `.venv` without `pip`, `setuptools`, or `wheel` by default; add `--seed` if a tool expects `pip` inside the environment. uv does not require activation when you run commands from the project root: `uv run`, `uv pip`, and `uv sync` discover `.venv`. `uv run` and `uv sync` enforce the project's `pyproject.toml`/`uv.lock`, so packages installed manually with `uv pip install` may be removed on the next sync; add real dependencies with `uv add` or use `uv run --no-sync` for a temporary experiment.

**conda environments.** `conda activate` fails when the shell hook is missing (`conda init bash`, `conda init zsh`, `conda init powershell`, or `eval "$(conda shell.bash hook)"` for a one-off shell). List environments with `conda info --envs`; environments live under `~/miniforge3/envs/` or `~/.conda/envs/`. Keep pip and conda from fighting: install conda packages first, then pip packages, and avoid upgrading a conda-installed package with pip.

**IDE and Jupyter are separate consumers.** VS Code, PyCharm, and Jupyter servers cache an interpreter path and do not inherit a terminal's activation. Select `.venv/bin/python` explicitly in the IDE, and register the environment as a Jupyter kernel (see [Jupyter Kernels, Profiling, and Performance](./jupyter-kernels-and-profiling.md)).

## Solutions

### Safe default

Rebuild a clean environment with the standard library using an explicit interpreter, and always call `pip` through that interpreter:

```sh
deactivate 2>/dev/null || true
python3.15 -m venv .venv
source .venv/bin/activate
python -m pip install --upgrade pip
python -m pip install -r requirements.txt
python -c 'import sys; print(sys.executable)'
```

On Windows PowerShell:

```powershell
py -3.15 -m venv .venv
.venv\Scripts\Activate.ps1
python -m pip install -r requirements.txt
```

If PowerShell blocks the activation script (`running scripts is disabled on this system`), either allow local scripts for your user (`Set-ExecutionPolicy -Scope CurrentUser RemoteSigned`) or use `cmd` with `.venv\Scripts\activate.bat`, or Git Bash with `source .venv/Scripts/activate`.

Save and restore the working set when rebuilding:

```sh
# inside the old env
python -m pip freeze --exclude-editable > requirements.lock.txt
# recreate
rm -rf .venv
python3.15 -m venv .venv
.venv/bin/python -m pip install -r requirements.lock.txt
```

Keep `.venv/` in `.gitignore`, commit the lockfile or `requirements.lock.txt`, and document the create/activate commands in the README.

If you use uv, the equivalent project workflow avoids activation entirely:

```sh
uv venv --python 3.15
uv pip install -r requirements.txt     # pip-compatible interface into .venv
# or, for a project with pyproject.toml:
uv add requests
uv sync
uv run python app.py
```

### Alternatives and trade-offs

- **`uv venv`**: fastest creation, downloads a matching Python if needed, supports `--seed`, `--clear`, `--relocatable`, `--system-site-packages`. Trade-off: no `pip` inside by default and project syncs can overwrite ad-hoc installs. Recommended for new projects and CI.
- **`virtualenv` (PyPA)**: supports older Python versions and extra options (custom seeders, periodic updates, `--copies`). Trade-off: an extra tool to install and keep updated; `venv` covers modern Python. Use it for legacy interpreters or when you need its seeder behavior.
- **Poetry**: full dependency manager with `poetry.lock`; `poetry env use` picks the interpreter, `poetry install` creates and syncs the env, `poetry run` executes inside it. Trade-off: Poetry 2 has no built-in `shell` command, and external environments need `poetry env activate` or the shell plugin. Use `poetry config virtualenvs.in-project true` if you want `.venv` inside the repo for IDE discovery.
- **conda env**: manages Python plus C libraries and CUDA/R stacks in one environment; `conda env export --from-history > environment.yml` records only the packages you explicitly requested, and `conda env create -f environment.yml` recreates it. Trade-offs: large, slower, and pip/conda mixing needs discipline. Use conda when you need non-Python binary dependencies; otherwise a venv is lighter.
- **`--system-site-packages`**: useful for integrating OS-provided modules such as `python3-gi` or apt-installed ROS packages. Trade-off: hidden global dependencies and version conflicts; keep it off by default.
- **Docker/devcontainer**: the environment is part of the image, so every machine gets the same interpreter and libraries. Trade-off: slower iteration and image maintenance; still use a venv inside the image for non-root installs.
- **One env per project versus one shared env**: per-project environments prevent version conflicts; a shared "data science" env is convenient for ad-hoc work but becomes impossible to reproduce. Prefer per-project locks and let tools like `uv run --with` add one-off packages temporarily.

## Verify the fix

Run these checks in a fresh shell and in the IDE/Jupyter session:

```sh
which python
python -c 'import sys, os; print(sys.executable); print(sys.prefix); print(sys.base_prefix); assert sys.prefix != sys.base_prefix'
python -m pip --version
python -c 'import site; print(site.getsitepackages())'
```

Passing result: `sys.executable` and `pip` both resolve inside the environment, `sys.prefix` differs from `sys.base_prefix`, and `python -m pip list` shows the expected packages. In Jupyter or an IDE, run `import sys; print(sys.executable)` in the notebook or debugger and confirm it is the environment's interpreter. Then run the project's test command (`python -m pytest -q`) to prove imports resolve.

## Rollback and aftercare

- Exit the environment with `deactivate`; verify `echo "${VIRTUAL_ENV:-<unset>}"` is empty before removing anything.
- Delete only the environment directory you created: `rm -rf .venv` (after checking `pwd` and that no process uses it), `uv venv --clear` to recreate in place, `conda env remove -n <name>`, or `poetry env remove <python-version>` / `poetry env remove --all` (**DANGER**: removes Poetry-managed environments for the project; check `poetry env list` first).
- Restore dependencies from `requirements.before.txt` or the project lockfile: `.venv/bin/python -m pip install -r requirements.before.txt`.
- Aftercare: rebuild environments after a Python minor-version upgrade; run `python -m pip check` in CI; keep `.venv/` ignored; keep activation instructions and the exact Python version in the README; refresh the IDE interpreter and Jupyter kernel after rebuilding.

## Common mistakes

- Running `pip install` without activating and without `python -m pip`, so packages land in the system or another environment.
- Activating in one terminal and expecting an IDE, Jupyter kernel, or service in another process to see it.
- Moving or committing a virtual environment directory; both break paths and bloat the repository.
- Using `sudo pip` or `sudo` inside a venv; root-owned files are hard to clean up and usually hit PEP 668 on system Python.
- Creating the environment with `--system-site-packages` to "fix" a missing dependency, then chasing version conflicts.
- Running `source activate` instead of `source .venv/bin/activate`; the former only works for conda or old virtualenv wrappers.
- Expecting `poetry shell` to exist in Poetry 2, or forgetting that Poetry's env lives in the cache rather than `.venv`.
- Installing `ipykernel` only in the project env or only globally and expecting notebooks to bridge the two; the kernel must be registered from the env.
- Deleting `.venv` while a Jupyter kernel, language server, or debugger still holds files open.
- Letting `uv run`/`uv sync` and manual `pip install` fight over the same environment without deciding which one owns dependencies.

## Official documentation

- [venv — Creation of virtual environments](https://docs.python.org/3/library/venv.html) — `pyvenv.cfg`, activation scripts, `--system-site-packages`, `--upgrade`, and `--clear`.
- [uv: Using Python environments](https://docs.astral.sh/uv/pip/environments/) — `uv venv`, activation, `VIRTUAL_ENV`, and how uv discovers `.venv`.
- [Poetry: Managing environments](https://python-poetry.org/docs/managing-environments/) — `poetry env use`, `poetry env activate`, `poetry env info`, and in-project environments.

## Related pages

- [Install and Switch Python Versions](./install-and-switch-python.md)
- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Packaging and Reproducible Python Environments](./packaging-reproducible-environments.md)
- [Jupyter Kernels, Profiling, and Performance](./jupyter-kernels-and-profiling.md)
