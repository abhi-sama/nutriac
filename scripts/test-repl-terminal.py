"""Exercise the Nutria binary through a real POSIX line discipline."""
import os
import pathlib
import pty
import select
import signal
import subprocess
import sys
import tempfile
import termios
import time

PROMPT = b"nutria> "
COLOR_PROMPT = b"\x1b[1;36mnutria>\x1b[0m "
COLOR_PREVIEW = b"\x1b[36m=>\x1b[0m "


class Terminal:
    def __init__(self, binary, cwd, color="never", prompt=PROMPT, env=None):
        self.prompt = prompt
        self.master, self.slave = pty.openpty()
        self.original = termios.tcgetattr(self.slave)
        self.process = subprocess.Popen(
            [binary, "--repl", f"--color={color}"], cwd=cwd, env=env,
            stdin=self.slave, stdout=self.slave, stderr=self.slave,
        )
        os.set_blocking(self.master, False)
        assert self.exchange(b"") == self.prompt

    def exchange(self, send, expected_prompt=None):
        """Drive input and output together, even when a paste fills buffers."""
        out = bytearray()
        deadline = time.monotonic() + 8
        target = self.prompt if expected_prompt is None else expected_prompt
        while send or not out.endswith(target):
            wait = deadline - time.monotonic()
            if wait <= 0:
                raise AssertionError(f"missing prompt: tail={out[-160:]!r}")
            ready, writable, _ = select.select(
                [self.master], [self.master] if send else [], [], wait
            )
            if ready:
                out.extend(os.read(self.master, 65536))
            if writable:
                try:
                    sent = os.write(self.master, send[:4096])
                except BlockingIOError:
                    sent = 0
                send = send[sent:]
        return bytes(out).replace(b"\r\n", b"\n")

    def assert_restored(self):
        # Darwin marks input as pending reprocessing when canonical mode is
        # restored. Verify the flags users control and the next line read.
        actual = termios.tcgetattr(self.slave)
        original = self.original[:]
        if sys.platform == "darwin":
            pending = getattr(termios, "PENDIN", 0x20000000)
            actual[3] &= ~pending
            original[3] &= ~pending
        assert actual == original, (original, actual)
        os.write(self.master, b"canonical\n")
        assert select.select([self.slave], [], [], 1)[0]
        assert os.read(self.slave, 1024) == b"canonical\n"

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=2)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()
        os.close(self.slave)
        os.close(self.master)


def main(binary):
    with tempfile.TemporaryDirectory(prefix="nutria-repl-terminal-") as cwd:
        with Terminal(binary, cwd) as term:
            flags = termios.tcgetattr(term.slave)[3]
            assert not flags & (termios.ICANON | termios.ISIG)
            assert term.exchange(b"let n = 7\n").endswith(PROMPT)
            assert term.exchange(b"n = 99\x03").endswith(b"^C\n" + PROMPT)
            assert term.exchange(b"n\n") == b"n\n=> 7\n" + PROMPT
            more = b"... "
            assert term.exchange(b"fun Double(n: Int) Int {\n", more).endswith(more)
            assert term.exchange(b"discard this\x15", more).endswith(b"^U\n" + more)
            assert term.exchange(b"    ret n * 2\n", more).endswith(more)
            assert term.exchange(b"}\n") == b"}\n" + PROMPT
            assert term.exchange(b"Double(3)\n") == b"Double(3)\n=> 6\n" + PROMPT
            assert term.exchange(b"fun Aborted() {\n", more).endswith(more)
            assert term.exchange(b"    Println(99)\x03").endswith(b"^C\n" + PROMPT)
            assert b"undefined name Aborted" in term.exchange(b"Aborted()\n")
            assert b"error" in term.exchange(b"let = 1\n")
            assert term.exchange(b'let huge = """\n', more).endswith(more)
            assert term.exchange(b"x" * 33300 + b"\n", more).endswith(more)
            assert term.exchange(b"x" * 33300 + b"\n").endswith(b"REPL submission exceeds 64 KiB\n" + PROMPT)
            assert term.exchange(b"Double(n)\n") == b"Double(n)\n=> 14\n" + PROMPT
            for header, body in [
                (b"enum Phase {\n", b"    Ready, Done\n"),
                (b"rec Job {\n", b"    phase: Phase\n"),
                (b"Job::PhaseNow(self) Phase {\n", b"    ret self.phase\n"),
            ]:
                assert term.exchange(header, more).endswith(more)
                assert term.exchange(body, more).endswith(more)
                assert term.exchange(b"}\n") == b"}\n" + PROMPT
            command = b"Job { phase: Phase.Ready }.PhaseNow()\n"
            assert term.exchange(command) == command + b"=> Phase.Ready\n" + PROMPT

            assert term.exchange(b'Print("hello")\n').endswith(b"hello\n" + PROMPT)
            assert term.exchange(b'Print("")\n') == b'Print("")\n' + PROMPT
            assert term.exchange(b'Print()\n') == b'Print()\n' + PROMPT
            assert term.exchange(b'null\n') == b'null\n=> null\n' + PROMPT
            assert term.exchange(b'[Print("raw"), 2]\n').endswith(b"raw\n=> [null, 2]\n" + PROMPT)
            probe = b"[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]"
            assert term.exchange(probe + b"\n").endswith(
                b"=> [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, ...]\n" + PROMPT
            )
            p = b'Len("' + b"x" * 1500 + b'")\n'
            assert term.exchange(p).endswith(b"=> 1500\n" + PROMPT)
            p = b'Len("' + b"x" * (65536 - 7) + b'")\n'
            assert term.exchange(p).endswith(b"=> 65529\n" + PROMPT)
            p = b" " * 65537 + b"99\n"
            assert term.exchange(p).endswith(b"REPL input exceeds 64 KiB\n" + PROMPT)
            assert term.exchange(b"n\n") == b"n\n=> 7\n" + PROMPT
            os.write(term.master, b"\x04")
            assert term.process.wait(timeout=3) == 0
            term.assert_restored()

        with Terminal(binary, cwd) as term:
            term.process.send_signal(signal.SIGTERM)
            assert term.process.wait(timeout=3) == 128 + signal.SIGTERM
            term.assert_restored()

        color_env = dict(os.environ, TERM="xterm")
        color_env.pop("NO_COLOR", None)
        for mode, env, prompt, marker in [
            ("auto", color_env, COLOR_PROMPT, COLOR_PREVIEW),
            ("auto", dict(color_env, NO_COLOR="1"), PROMPT, b"=> "),
            ("auto", dict(color_env, TERM="dumb"), PROMPT, b"=> "),
            ("always", dict(color_env, NO_COLOR="1"), COLOR_PROMPT, COLOR_PREVIEW),
            ("never", color_env, PROMPT, b"=> "),
        ]:
            with Terminal(binary, cwd, mode, prompt, env) as term:
                assert term.exchange(b"7\n") == b"7\n" + marker + b"7\n" + prompt
                command = b'Println("raw")\n'
                assert term.exchange(command) == command + b"raw\n" + prompt
                command = b'[Print("raw"), 2]\n'
                assert term.exchange(command) == command + b"raw\n" + marker + b"[null, 2]\n" + prompt
                os.write(term.master, b"\x04")
                assert term.process.wait(timeout=3) == 0
                term.assert_restored()

        # Character devices that aren't a TTY should not produce a prompt.
        with open(os.devnull, "rb") as devnull:
            got = subprocess.run(
                [binary, "--repl"], cwd=cwd, stdin=devnull,
                capture_output=True, timeout=3, check=True,
            )
            assert not got.stdout and not got.stderr
        got = subprocess.run(
            [binary, "--repl", "--color=always"], cwd=cwd, input=probe + b"\n",
            capture_output=True, timeout=3, check=True,
        )
        assert got.stdout == probe + b"\n" and not got.stderr
        assert not list(pathlib.Path(cwd).iterdir())
    print("REPL terminal checks passed")


if __name__ == "__main__":
    main(os.path.abspath(sys.argv[1]))
