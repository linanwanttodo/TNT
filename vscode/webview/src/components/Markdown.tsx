import * as React from "react"
import ReactMarkdown from "react-markdown"
import remarkGfm from "remark-gfm"
import {
  CodeBlock,
  CodeBlockActions,
  CodeBlockContent,
  CodeBlockCopyButton,
  CodeBlockHeader,
  CodeBlockLine,
  CodeBlockTitle,
} from "@/components/ui/code-block"
import { highlightCode } from "@/lib/highlighter"
import { cn } from "@/lib/utils"

interface HastNode {
  type?: string
  tagName?: string
  value?: string
  properties?: { className?: unknown }
  children?: HastNode[]
}

function textOf(node: HastNode | undefined): string {
  if (!node) return ""
  if (node.type === "text") return node.value ?? ""
  return (node.children ?? []).map(textOf).join("")
}

function extractFence(node: unknown): { code: string; language?: string } {
  const pre = node as HastNode | undefined
  const codeNode = pre?.children?.find((child) => child.tagName === "code")
  const className = Array.isArray(codeNode?.properties?.className)
    ? String(codeNode?.properties?.className[0] ?? "")
    : ""
  const language = /language-([\w#+-]+)/.exec(className)?.[1]?.toLowerCase()
  return { code: textOf(codeNode).replace(/\n$/, ""), language }
}

function useHighlightedCode(code: string, language: string | undefined): React.ReactNode[][] | null {
  const [lines, setLines] = React.useState<React.ReactNode[][] | null>(null)
  React.useEffect(() => {
    if (!language) {
      setLines(null)
      return
    }
    let alive = true
    highlightCode(code, language)
      .then((result) => {
        if (alive) setLines(result)
      })
      .catch(() => {
        if (alive) setLines(null)
      })
    return () => {
      alive = false
    }
  }, [code, language])
  return lines
}

function CodeFence({ code, language }: { code: string; language?: string }) {
  const lines = useHighlightedCode(code, language)
  const lineCount = code.split("\n").length
  return (
    <CodeBlock className="my-3">
      <CodeBlockHeader>
        <CodeBlockTitle>{language ?? "text"}</CodeBlockTitle>
        <CodeBlockActions>
          <CodeBlockCopyButton value={code} />
        </CodeBlockActions>
      </CodeBlockHeader>
      <CodeBlockContent lineNumbers={lineCount > 4}>
        {lines
          ? lines.map((tokens, index) => (
              <CodeBlockLine key={index}>{tokens.length > 0 ? tokens : "\u00a0"}</CodeBlockLine>
            ))
          : code}
      </CodeBlockContent>
    </CodeBlock>
  )
}

export function Markdown({ children, className }: { children: string; className?: string }) {
  return (
    <div className={cn("typeset typeset-docs", className)}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          pre({ node, children }) {
            const { code, language } = extractFence(node)
            if (code || language) return <CodeFence code={code} language={language} />
            return <pre>{children}</pre>
          },
          code({ children }) {
            return (
              <code className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-[0.85em] font-medium text-foreground">
                {children}
              </code>
            )
          },
          a({ href, children }) {
            return (
              <a
                href={href}
                target="_blank"
                rel="noreferrer"
                className="text-blue-600 underline underline-offset-2 dark:text-blue-400"
              >
                {children}
              </a>
            )
          },
        }}
      >
        {children}
      </ReactMarkdown>
    </div>
  )
}
