#!/usr/bin/env python3
"""把 data/skillhub-source 下的本地技能包导入 SkillHub 注册中心。

导入口径（与运营确认）：
    命名空间   按源 handle 建 TEAM 命名空间，下划线转连字符（服务端 slug 不允许下划线）
    名称补全   name 缺失或 slugify 后为空时用源目录名兜底，原名称保留到 frontmatter 的 title
    版本口径   以 SKILL.md frontmatter 内的 version 为准，缺失或非 semver 时回落到 _index.json

用法:
    export SKILLHUB_IMPORT_TOKEN=sk_xxx          # 发布用（Bearer）
    export SKILLHUB_ADMIN_USER=admin
    export SKILLHUB_ADMIN_PASSWORD=xxx           # 建命名空间用（会话 + CSRF）
    python3 scripts/import-local-skills.py --dry-run       # 只做转换和预检，不写入
    python3 scripts/import-local-skills.py --only handle/slug
    python3 scripts/import-local-skills.py                 # 建命名空间 + 全量导入

数据约定:
    data/skillhub-source/_index.json          每条 {"skill": "handle/slug", "version": "x.y.z"}
    data/skillhub-source/<handle>/<slug>/**    技能文件，SKILL.md 在该目录根部
"""

import argparse
import hashlib
import http.cookiejar
import io
import json
import os
import pathlib
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile

import yaml

REPO = pathlib.Path(__file__).resolve().parent.parent
SOURCE = REPO / "data" / "skillhub-source"
SEMVER = re.compile(r"^\d+\.\d+\.\d+")
NAMESPACE_SLUG = re.compile(r"^[a-z0-9][a-z0-9-]{2,63}$")


class SkillError(Exception):
    """单个技能无法转换成合法发布包。"""


def slugify(value: str) -> str:
    """复刻服务端 skill.Slugify：只保留 ASCII 字母数字，其余折叠为单个连字符。

    TIPS: 纯中文名称在这里会折叠成空串，服务端随后返回 ErrInvalidPackage，
    所以必须在打包前就用源目录名兜底，否则错误信息看不出是名称问题。
    """
    out, dash = [], False
    for ch in value.lower().strip():
        if ch.isascii() and (ch.isalpha() or ch.isdigit()):
            out.append(ch)
            dash = False
        elif out and not dash:
            out.append("-")
            dash = True
    return "".join(out).strip("-")


def namespace_slug(handle: str) -> str:
    """把源 handle 映射为合法命名空间 slug：小写 + 下划线转连字符。"""
    slug = handle.strip().lower().replace("_", "-")
    if not NAMESPACE_SLUG.match(slug):
        raise SkillError(f"handle 无法映射为合法命名空间 slug: {handle}")
    return slug


def split_frontmatter(text: str):
    """拆出 YAML frontmatter 与正文；没有合法 frontmatter 时返回 (None, 全文)。"""
    text = text.replace("\r\n", "\n")
    if not text.startswith("---\n"):
        return None, text
    end = text[4:].find("\n---")
    if end < 0:
        return None, text
    return text[4 : 4 + end], text[4 + end + 4 :].lstrip("\n")


def salvage_frontmatter(raw: str):
    """源 frontmatter YAML 不合法时，逐行抢救出 name/description/version。

    TIPS: 服务端用的也是 YAML 解析器，坏 frontmatter 必然被拒，所以这里只能重建成
    合法映射；原始内容整段保留到 sourceFrontmatter，不丢信息也不参与解析。
    """
    lines = raw.split("\n")
    salvaged = {}
    for key in ("name", "description", "version"):
        for position, line in enumerate(lines):
            match = re.match(rf"^{key}:\s*(.*)$", line)
            if not match:
                continue
            value = match.group(1).strip()
            if not value:
                # 值写在后续缩进行上，收集到下一个顶格键为止。
                collected = []
                for following in lines[position + 1 :]:
                    if not following.strip():
                        continue
                    if re.match(r"^\S+:", following):
                        break
                    collected.append(following.strip())
                value = " ".join(collected)
            salvaged[key] = value.strip().strip("\"'")
            break
    salvaged["sourceFrontmatter"] = raw
    return salvaged


def derive_description(body: str) -> str:
    """无 frontmatter 时，从正文首个实义段落提取描述。"""
    for line in body.split("\n"):
        line = line.strip()
        if len(line) < 20:
            continue
        if line.startswith(("#", ">", "-", "*", "|", "```", "<!--")):
            continue
        if re.match(r"^\*\*[A-Za-z ]+:\*\*", line):  # **Version:** 之类的元信息行
            continue
        return line
    raise SkillError("正文中找不到可用作 description 的段落")


def build_skill_md(text: str, directory_name: str, index_version: str):
    """把源 SKILL.md 规范化为服务端可解析的形式，返回 (内容, slug, name, 修复记录)。"""
    raw, body = split_frontmatter(text)
    fixes = []
    if raw is None:
        frontmatter = {}
        fixes.append("无 frontmatter，已合成")
    else:
        try:
            frontmatter = yaml.safe_load(raw) or {}
            if not isinstance(frontmatter, dict):
                raise yaml.YAMLError("frontmatter 不是键值映射")
        except yaml.YAMLError:
            frontmatter = salvage_frontmatter(raw)
            fixes.append("源 frontmatter YAML 不合法，已抢救 name/description/version 并原样留存")

    def text_field(*keys):
        for key in keys:
            value = frontmatter.get(key)
            if isinstance(value, str) and value.strip():
                return value.strip()
        return ""

    # 名称：slugify 为空就用源目录名兜底，原名称转存到 title 不丢。
    name = text_field("name")
    if not slugify(name):
        original = name or text_field("title", "displayName")
        if original and not text_field("title"):
            frontmatter["title"] = original
        frontmatter["name"] = directory_name
        name = directory_name
        fixes.append(f"name 兜底为目录名（原 {original!r}）" if original else "name 缺失，兜底为目录名")

    # 描述：优先 description，其次 summary，最后从正文提取。
    description = text_field("description")
    if not description:
        description = text_field("summary")
        if description:
            fixes.append("description 取自 summary")
        else:
            description = derive_description(body)
            fixes.append("description 取自正文首段")
        frontmatter["description"] = description

    # 版本：以 SKILL.md 内的为准，缺失或非 semver 回落索引。
    version = text_field("version")
    if not version and isinstance(frontmatter.get("metadata"), dict):
        nested = frontmatter["metadata"].get("version")
        version = nested.strip() if isinstance(nested, str) else ""
    if version and SEMVER.match(version):
        if version != index_version:
            fixes.append(f"版本以 SKILL.md 为准 {version}（索引记 {index_version}）")
    else:
        if version:
            fixes.append(f"SKILL.md 版本 {version!r} 非 semver，回落索引 {index_version}")
        else:
            fixes.append(f"SKILL.md 无版本，取索引 {index_version}")
        version = index_version
    frontmatter["version"] = version

    slug = slugify(name)
    if not slug:
        raise SkillError(f"name 仍无法生成 slug: {name!r}")

    rendered = yaml.safe_dump(frontmatter, allow_unicode=True, default_flow_style=False, sort_keys=False)
    return f"---\n{rendered}---\n\n{body}", slug, name, version, fixes


def build_zip(directory: pathlib.Path, index_version: str):
    skill_md = directory / "SKILL.md"
    if not skill_md.exists():
        raise SkillError("缺少 SKILL.md")
    content, slug, name, version, fixes = build_skill_md(
        skill_md.read_text(encoding="utf-8"), directory.name, index_version
    )
    entries = [("SKILL.md", content.encode("utf-8"))]
    for path in sorted(directory.rglob("*")):
        if not path.is_file() or path == skill_md:
            continue
        entries.append((str(path.relative_to(directory)), path.read_bytes()))

    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for arcname, data in entries:
            archive.writestr(arcname, data)

    # 内容指纹：用于区分「同一技能被源站重复上架」和「两个不同技能撞坐标」。
    fingerprint = hashlib.sha256()
    for arcname, data in entries:
        fingerprint.update(arcname.encode("utf-8"))
        fingerprint.update(hashlib.sha256(data).digest())
    return buffer.getvalue(), slug, name, version, fixes, fingerprint.hexdigest()


class Client:
    """SkillHub HTTP 客户端：发布走 Bearer，命名空间管理走会话 + CSRF。"""

    def __init__(self, registry: str):
        self.registry = registry.rstrip("/")
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))

    def _cookie(self, name: str):
        for cookie in self.jar:
            if cookie.name == name:
                return cookie.value
        return None

    def login(self, username: str, password: str):
        self.opener.open(f"{self.registry}/api/v1/auth/methods", timeout=30).read()
        body = json.dumps({"username": username, "password": password}).encode()
        request = urllib.request.Request(
            f"{self.registry}/api/v1/auth/local/login",
            data=body,
            method="POST",
            headers={"Content-Type": "application/json", "X-XSRF-TOKEN": self._cookie("XSRF-TOKEN") or ""},
        )
        return json.loads(self.opener.open(request, timeout=30).read())

    def create_namespace(self, slug: str, display_name: str, description: str):
        body = json.dumps({"slug": slug, "displayName": display_name, "description": description}).encode()
        request = urllib.request.Request(
            f"{self.registry}/api/v1/namespaces",
            data=body,
            method="POST",
            headers={"Content-Type": "application/json", "X-XSRF-TOKEN": self._cookie("XSRF-TOKEN") or ""},
        )
        return json.loads(self.opener.open(request, timeout=30).read())

    def publish(self, token: str, namespace: str, payload: bytes, filename: str):
        boundary = uuid.uuid4().hex
        body = b"".join(
            [
                f"--{boundary}\r\n".encode(),
                f'Content-Disposition: form-data; name="file"; filename="{filename}"\r\n'.encode(),
                b"Content-Type: application/zip\r\n\r\n",
                payload,
                f"\r\n--{boundary}\r\n".encode(),
                b'Content-Disposition: form-data; name="visibility"\r\n\r\nPUBLIC\r\n',
                f"--{boundary}--\r\n".encode(),
            ]
        )
        request = urllib.request.Request(
            f"{self.registry}/api/cli/v1/skills/{namespace}/publish",
            data=body,
            method="POST",
            headers={"Authorization": f"Bearer {token}", "Content-Type": f"multipart/form-data; boundary={boundary}"},
        )
        with urllib.request.urlopen(request, timeout=180) as response:
            return json.loads(response.read())


def describe_error(error: Exception) -> str:
    if isinstance(error, urllib.error.HTTPError):
        return f"HTTP {error.code}: {error.read().decode(errors='replace')[:300]}"
    return f"{type(error).__name__}: {error}"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--registry", default=os.environ.get("SKILLHUB_IMPORT_REGISTRY", "https://skillhub.juggle.im"))
    parser.add_argument("--only", action="append", help="只处理指定 handle/slug，可重复")
    parser.add_argument("--dry-run", action="store_true", help="只做转换与预检，不调用任何写接口")
    parser.add_argument("--skip-namespaces", action="store_true", help="跳过命名空间创建步骤")
    args = parser.parse_args()

    index = {entry["skill"]: entry["version"] for entry in json.loads((SOURCE / "_index.json").read_text())}
    targets = args.only or list(index)

    # 阶段一：离线转换与预检，任何失败都不会进入写入阶段。
    prepared, failed = [], []
    for key in targets:
        version = index.get(key)
        if version is None:
            failed.append((key, "不在 _index.json 中"))
            continue
        handle, _, directory = key.partition("/")
        try:
            payload, slug, name, resolved, fixes, fingerprint = build_zip(SOURCE / key, version)
            prepared.append(
                {
                    "key": key,
                    "namespace": namespace_slug(handle),
                    "handle": handle,
                    "slug": slug,
                    "name": name,
                    "version": resolved,
                    "payload": payload,
                    "fixes": fixes,
                    "fingerprint": fingerprint,
                }
            )
        except SkillError as error:
            failed.append((key, str(error)))
        except Exception as error:  # noqa: BLE001
            failed.append((key, describe_error(error)))

    # 命名空间内 slug 冲突会被服务端 ON CONFLICT DO UPDATE 静默合并，必须提前拦。
    # 内容指纹相同的判为源站重复上架，去重后照常导入；指纹不同才是真冲突。
    seen, deduped, kept = {}, [], []
    for item in prepared:
        coordinate = f"{item['namespace']}/{item['slug']}"
        previous = seen.get(coordinate)
        if previous is None:
            seen[coordinate] = item
            kept.append(item)
        elif previous["fingerprint"] == item["fingerprint"]:
            deduped.append((item["key"], previous["key"], coordinate))
        else:
            failed.append((item["key"], f"与 {previous['key']} 撞坐标且内容不同: @{coordinate}"))
    prepared = kept

    for item in prepared:
        marker = "  ".join(item["fixes"]) if item["fixes"] else ""
        print(f"[prepared] {item['key']} -> @{item['namespace']}/{item['slug']} v{item['version']}"
              + (f"  <{marker}>" if marker else ""))

    namespaces = sorted({(item["namespace"], item["handle"]) for item in prepared})
    for key, primary, coordinate in deduped:
        print(f"[dedup] {key} 与 {primary} 内容一致，已合并到 @{coordinate}")
    print(f"\n待建命名空间 {len(namespaces)} 个，待发布技能 {len(prepared)} 个，"
          f"源站重复 {len(deduped)} 个，预检失败 {len(failed)} 个")
    for key, reason in failed:
        print(f"  [fail] {key}: {reason}")

    if args.dry_run:
        return 1 if failed else 0

    token = os.environ.get("SKILLHUB_IMPORT_TOKEN", "")
    if not token:
        print("缺少环境变量 SKILLHUB_IMPORT_TOKEN", file=sys.stderr)
        return 2

    client = Client(args.registry)

    if not args.skip_namespaces:
        username = os.environ.get("SKILLHUB_ADMIN_USER", "")
        password = os.environ.get("SKILLHUB_ADMIN_PASSWORD", "")
        if not username or not password:
            print("建命名空间需要 SKILLHUB_ADMIN_USER / SKILLHUB_ADMIN_PASSWORD", file=sys.stderr)
            return 2
        client.login(username, password)
        created, existed = 0, 0
        for slug, handle in namespaces:
            try:
                client.create_namespace(slug, handle, f"Imported from skillhub source handle {handle}")
                created += 1
            except urllib.error.HTTPError as error:
                # 409 表示命名空间已存在，重跑脚本时属正常路径。
                if error.code == 409:
                    existed += 1
                    continue
                failed.append((f"namespace:{slug}", describe_error(error)))
        print(f"\n命名空间：新建 {created}，已存在 {existed}")

    published = 0
    for item in prepared:
        try:
            client.publish(token, item["namespace"], item["payload"], f"{item['slug']}.zip")
            published += 1
            print(f"[ok] @{item['namespace']}/{item['slug']} v{item['version']}")
        except Exception as error:  # noqa: BLE001
            failed.append((item["key"], describe_error(error)))

    print(f"\n发布成功 {published} / {len(prepared)}，失败合计 {len(failed)}")
    for key, reason in failed:
        print(f"  [fail] {key}: {reason}")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
