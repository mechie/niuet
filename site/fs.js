// fs.js gives the app's Go code (syscall/fs_js.go) a Node-style fs held
// in memory, for its photos folder, /photos. sw.js keeps the files in
// IndexedDB (demoFS.load, demoFS.changed). What the app never does fails
// as "not implemented on js". Loaded before wasm_exec.js, which only stubs
// fs when there is none.
"use strict";
(() => {
  const constants = {
    O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536,
  };
  const files = new Map(); // path → {data, mtime}
  const dirs = new Set(["/", "/photos", "/tmp"]); // /tmp: big uploads, never kept
  const fds = new Map();
  let nextFd = 3;

  const fail = (code) => Object.assign(new Error(code), { code });
  const parent = (path) => path.slice(0, path.lastIndexOf("/")) || "/";

  function stat(path) {
    const dir = dirs.has(path);
    const f = files.get(path);
    if (!dir && !f) return null;
    const size = f ? f.data.length : 0, t = f ? f.mtime : 0;
    return {
      dev: 0, ino: 0, mode: dir ? 0o40755 : 0o100644, nlink: 1, uid: 0, gid: 0, rdev: 0, size,
      blksize: 4096, blocks: Math.ceil(size / 512), atimeMs: t, mtimeMs: t, ctimeMs: t,
      isDirectory: () => dir,
    };
  }

  // resize sets a file's length, with room to grow into (f.room, which
  // f.data is the start of), so appending doesn't copy the whole file each
  // time. Bytes it adds are zeros.
  function resize(f, n) {
    if (n > f.data.length) {
      if (!f.room || n > f.room.length) {
        const room = new Uint8Array(Math.max(n, f.data.length * 2));
        room.set(f.data);
        f.room = room;
      } else {
        f.room.fill(0, f.data.length, n);
      }
    }
    f.data = (f.room ?? f.data).subarray(0, n);
  }

  // changed tells sw.js what to keep: the photo, or null for one that's
  // gone.
  function changed(path) {
    if (!path.startsWith("/photos/") || path.endsWith(".tmp")) return; // .tmp: until it has its name
    const f = files.get(path);
    demoFS.changed(path, f ? f.data.slice() : null); // just the file, not its room
  }

  let out = "";
  const decoder = new TextDecoder();

  globalThis.fs = {
    constants,
    writeSync(fd, buf) {
      out += decoder.decode(buf);
      const nl = out.lastIndexOf("\n");
      if (nl !== -1) {
        console.log(out.slice(0, nl));
        out = out.slice(nl + 1);
      }
      return buf.length;
    },
    write(fd, buf, offset, length, position, cb) {
      if (fd === 1 || fd === 2) return cb(null, this.writeSync(fd, buf.subarray(offset, offset + length)));
      const h = fds.get(fd);
      const f = h && files.get(h.path);
      if (!f || !h.write) return cb(fail("EBADF"));
      const at = position ?? (h.append ? f.data.length : h.pos);
      if (at + length > f.data.length) resize(f, at + length);
      f.data.set(buf.subarray(offset, offset + length), at);
      f.mtime = Date.now();
      if (position == null) h.pos = at + length;
      h.dirty = true;
      cb(null, length);
    },
    read(fd, buf, offset, length, position, cb) {
      const h = fds.get(fd);
      const f = h && files.get(h.path);
      if (!f) return cb(fail("EBADF"));
      const at = position ?? h.pos;
      const n = Math.max(0, Math.min(length, f.data.length - at));
      buf.set(f.data.subarray(at, at + n), offset);
      if (position == null) h.pos = at + n;
      cb(null, n);
    },
    open(path, flags, mode, cb) {
      const fd = nextFd++;
      if (dirs.has(path)) {
        fds.set(fd, { path, pos: 0 });
        return cb(null, fd);
      }
      let f = files.get(path);
      if (f && flags & constants.O_CREAT && flags & constants.O_EXCL) return cb(fail("EEXIST"));
      let dirty = false;
      if (!f) {
        if (!(flags & constants.O_CREAT)) return cb(fail("ENOENT"));
        if (!dirs.has(parent(path))) return cb(fail("ENOENT"));
        f = { data: new Uint8Array(0), mtime: Date.now() };
        files.set(path, f);
        dirty = true;
      } else if (flags & constants.O_TRUNC) {
        f.data = new Uint8Array(0);
        f.room = null;
        dirty = true;
      }
      fds.set(fd, { path, pos: 0, write: (flags & 3) !== 0, append: !!(flags & constants.O_APPEND), dirty });
      cb(null, fd);
    },
    close(fd, cb) {
      const h = fds.get(fd);
      fds.delete(fd);
      if (h && h.dirty) changed(h.path);
      cb(null);
    },
    fstat(fd, cb) {
      const h = fds.get(fd);
      const s = h && stat(h.path);
      s ? cb(null, s) : cb(fail("EBADF"));
    },
    stat(path, cb) {
      const s = stat(path);
      s ? cb(null, s) : cb(fail("ENOENT"));
    },
    lstat(path, cb) { this.stat(path, cb); },
    mkdir(path, perm, cb) {
      if (dirs.has(path) || files.has(path)) return cb(fail("EEXIST"));
      if (!dirs.has(parent(path))) return cb(fail("ENOENT"));
      dirs.add(path);
      cb(null);
    },
    readdir(path, cb) {
      if (!dirs.has(path)) return cb(fail("ENOENT"));
      const names = [...files.keys(), ...dirs].filter((p) => p !== path && parent(p) === path).map((p) => p.slice(path.length + (path === "/" ? 0 : 1)));
      cb(null, names);
    },
    rename(from, to, cb) {
      const f = files.get(from);
      if (!f || !dirs.has(parent(to))) return cb(fail("ENOENT"));
      if (dirs.has(to)) return cb(fail("EISDIR"));
      files.delete(from);
      files.set(to, f);
      changed(from);
      changed(to);
      cb(null);
    },
    unlink(path, cb) {
      if (!files.delete(path)) return cb(fail("ENOENT"));
      changed(path);
      cb(null);
    },
    rmdir(path, cb) {
      dirs.delete(path) ? cb(null) : cb(fail("ENOENT"));
    },
    ftruncate(fd, length, cb) { cb(fail("ENOSYS")); },
    truncate(path, length, cb) { cb(fail("ENOSYS")); },
    fsync(fd, cb) { cb(null); },
    chmod(path, mode, cb) { cb(null); },
    fchmod(fd, mode, cb) { cb(null); },
    chown(path, uid, gid, cb) { cb(null); },
    fchown(fd, uid, gid, cb) { cb(null); },
    lchown(path, uid, gid, cb) { cb(null); },
    utimes(path, atime, mtime, cb) {
      const f = files.get(path);
      if (f) f.mtime = mtime * 1000;
      f || dirs.has(path) ? cb(null) : cb(fail("ENOENT"));
    },
    link(path, to, cb) { cb(fail("ENOSYS")); },
    symlink(path, link, cb) { cb(fail("ENOSYS")); },
    readlink(path, cb) { cb(fail("ENOSYS")); },
  };

  const demoFS = globalThis.demoFS = {
    // load puts back what was kept: [path, data].
    load(entries) {
      files.clear();
      for (const [path, data] of entries) files.set(path, { data, mtime: Date.now() });
    },
    changed(path, data) {},
  };
})();
