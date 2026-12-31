import Foundation
import XCTest

final class MarkdownBlocksTests: XCTestCase {
    func testOnlyProseChangesAndCodePanelGetsTheLiteral() {
        let prose = "**示例。**后续"
        let literal = "\(prose)\nC:\\Users\\me\\.config\n表格\n|a|b|\n|---|---|\n\n"
        for marker in ["~~~", "```", "````", "~~~~"] {
            let source = "\(marker)md\n\(literal)\n\(marker)"
            XCTAssertEqual(MarkdownSplitter.split(source), [
                MarkdownBlock(id: 0, text: literal, kind: .code(language: "md"))
            ])
            XCTAssertEqual(CJKStrong.rescue("\(source)\n\(prose)"), "\(source)\n**示例**。后续")
        }
    }

    func testOnlyACompleteMatchingFenceClosesTheBlockAtEveryPrefix() {
        for marker in ["````", "~~~~"] {
            let other = marker == "````" ? "~~~~" : "````"
            let lines = ["甲", String(marker.dropLast()), "[^one]: 内部", other, "[^two]: 内部",
                         marker + other, "\(marker) ~", "\(marker) suffix", "    \(marker)", "乙"]
            var source = marker + "text"
            var body: [String] = []
            for line in lines {
                body.append(line)
                source += "\n" + line
                XCTAssertEqual(MarkdownSplitter.splitStreaming(source), [
                    MarkdownBlock(id: 0, text: body.joined(separator: "\n"), kind: .code(language: "text"))
                ])
            }
            let code = MarkdownBlock(id: 0, text: lines.joined(separator: "\n"), kind: .code(language: "text"))
            for close in [marker, "   \(marker)\(marker.prefix(1))\t "] {
                let complete = "\(source)\n\(close)"
                XCTAssertEqual(MarkdownSplitter.split(complete), [code])
                XCTAssertEqual(MarkdownSplitter.splitStreaming(complete), [code])
                let crlf = "\(complete)\n结束".replacingOccurrences(of: "\n", with: "\r\n")
                XCTAssertEqual(MarkdownSplitter.split(crlf), [code, MarkdownBlock(id: 1, text: "结束", kind: .prose)])
            }
        }
    }

    func testCodeNeitherDefinesNorConsumesFootnotesOrLinks() {
        let body = "甲\n~~~\n[^out] [x][id]\n[^in]: 内部\n[id]: /inside\n乙"
        let source = "~~~~\n\(body)\n~~~~\n正文[^out] [x][id]\n\n[^out]: 外部\n[id]: /outside"
        XCTAssertEqual(MarkdownSplitter.split(source), [
            MarkdownBlock(id: 0, text: body, kind: .code(language: "")),
            MarkdownBlock(id: 1, text: "正文¹ [x][id]\n\n[id]: /outside", kind: .prose),
            MarkdownBlock(id: 2, text: "1. 外部", kind: .footnotes)
        ])
    }

    func testBlankLinesInLongCodeAreNeverStreamingCutPoints() {
        for marker in ["````", "~~~~"] {
            let prefix = String(repeating: "前", count: 520) + "\n\n前文\n\n段落\n\n"
            let body = "甲\n\(marker.dropLast())\n\n一\n\n二\n\n三\n\n四\n\n乙"
            let open = "\(prefix)\(marker)\n\(body)"
            for suffix in ["", "\n尾", "\n尾\n\(marker)", "\n尾\n\(marker)\n正文"] {
                let blocks = MarkdownSplitter.splitStreaming(open + suffix)
                XCTAssertEqual(blocks, MarkdownSplitter.split(open + suffix))
                XCTAssertEqual(blocks.filter(\.isCode).map(\.text), [body + (suffix.isEmpty ? "" : "\n尾")])
            }
        }
    }

    func testFenceIndentAndBackticksInInfo() {
        XCTAssertEqual(MarkdownSplitter.split("  ```swift\n a\n   b  \n```"), [
            MarkdownBlock(id: 0, text: "a\n b  ", kind: .code(language: "swift"))
        ])
        XCTAssertEqual(MarkdownSplitter.split("```a`b\n正文").map(\.kind), [.prose])
        XCTAssertEqual(MarkdownSplitter.split("    ~~~\n正文").map(\.kind), [.prose])
        XCTAssertEqual(MarkdownSplitter.split("~~~\n~~~").map(\.text), [""])
    }

    func testDetailsWithoutASummaryStillHaveADisclosureLabel() {
        for summary in ["", "<summary>  </summary>", "<summary><b></b></summary>"] {
            let source = "<details>\(summary)核对完成</details>"
            XCTAssertEqual(MarkdownSplitter.split(source), [
                MarkdownBlock(id: 0, text: "核对完成", kind: .details(summary: "详情"))
            ])
        }
    }

    func testSummaryIsPlainTextAndTagsInsideCodeAreLiteral() {
        let code = "~~~~\n~~~\n<summary>保留</summary>\n</details>\n**示例。**后续\n~~~~"
        let source = "<details><summary> <b>标题</b> </summary>\n\(code)\n</details>"
        XCTAssertEqual(MarkdownSplitter.split(source), [
            MarkdownBlock(id: 0, text: code, kind: .details(summary: "标题"))
        ])
        XCTAssertEqual(CJKStrong.rescue(code), code)
    }
}
