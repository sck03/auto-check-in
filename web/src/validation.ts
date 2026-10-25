const encoder = new TextEncoder()

export function utf8Length(value: string) {
  return encoder.encode(value).length
}

export function validatedName(value: string, kind: '账号' | '站点') {
  const name = value.trim()
  if (!name || utf8Length(name) > 120)
    throw new Error(kind + '名称须为 1 至 120 个 UTF-8 字节，中文通常最多 40 字。')
  return name
}
