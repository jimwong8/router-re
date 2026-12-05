#!/usr/bin/env python3
"""给 router-agent 建一个专用本机账号，和管理员密码解耦。

为什么需要：agent 用管理员口令访问本机 mgmtd。管理员一改密码，agent 立刻
401，中心就"连不上"了。现实中密码本来就该定期改，不该每次都去同步一个
守护进程。

账号表在 users.json（MGM_USER_FILE），哈希格式 pbkdf2-sha256$iter$b64salt$b64dk。
这里直接写文件而不是调 API：调 API 需要当前管理员密码，而脚本的整个目的
就是不需要它。

幂等：同名账号已存在就更新密码，不重复添加。
"""
import base64
import hashlib
import json
import os
import secrets
import string
import sys
import time

USERS = "/var/lib/router-re/users.json"
AGENT_ENV = "/etc/router-re/agent.env"
ACCOUNT = "cloud-agent"
ITER = 100000
SALT_LEN = 16
DK_LEN = 32


def hash_password(pw: str) -> str:
    salt = secrets.token_bytes(SALT_LEN)
    dk = hashlib.pbkdf2_hmac("sha256", pw.encode(), salt, ITER, DK_LEN)
    return "pbkdf2-sha256$%d$%s$%s" % (
        ITER,
        base64.b64encode(salt).decode(),
        base64.b64encode(dk).decode(),
    )


def main() -> int:
    if not os.path.exists(USERS):
        print("账号表不存在：%s（mgmtd 必须先以 MGM_USER_FILE 启动过一次）" % USERS)
        return 1

    with open(USERS, encoding="utf-8") as f:
        data = json.load(f)

    users = data.get("users") or []
    if not isinstance(users, list):
        print("users.json 结构异常：users 不是数组")
        return 1

    alpha = string.ascii_letters + string.digits
    pw = "".join(secrets.choice(alpha) for _ in range(28))

    entry = {
        "username": ACCOUNT,
        "password_hash": hash_password(pw),
        "role": "admin",  # 进入管理要能执行升级/重启，先给足；只读角色见 README
        "enabled": True,
        "created_at": int(time.time()),
        "last_login": 0,
        "password_changed_at": 0,
    }

    replaced = False
    for i, u in enumerate(users):
        if u.get("username") == ACCOUNT:
            entry["created_at"] = u.get("created_at", entry["created_at"])
            users[i] = entry
            replaced = True
            break
    if not replaced:
        users.append(entry)
    data["users"] = users

    tmp = USERS + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=1)
    os.chmod(tmp, 0o600)
    os.replace(tmp, USERS)  # 原子替换，别让半截 JSON 挡住 mgmtd 启动
    print("[1] %s 账号已写入 %s（%s）" % (ACCOUNT, USERS, "更新" if replaced else "新增"))

    # 口令落 600 文件备查，再注入 agent 的环境文件
    pwfile = "/root/.%s-password" % ACCOUNT
    old = os.umask(0o077)
    try:
        with open(pwfile, "w", encoding="utf-8") as f:
            f.write(pw + "\n")
        os.chmod(pwfile, 0o600)
        with open(AGENT_ENV, "w", encoding="utf-8") as f:
            f.write("MGM_ADMIN_USER=%s\nMGM_ADMIN_PASSWORD=%s\n" % (ACCOUNT, pw))
        os.chmod(AGENT_ENV, 0o600)
    finally:
        os.umask(old)
    print("[2] agent 环境已切换到 %s（口令存 %s，0600）" % (ACCOUNT, pwfile))
    return 0


if __name__ == "__main__":
    sys.exit(main())
