import type { AL_BaseManga } from "@/api/generated/types"
import { createElement, MouseEvent } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { MediaEntryCard } from "./media-entry-card"

type LinkProps = { href?: string, onClick?: (e: MouseEvent) => void }

const links = vi.hoisted(() => [] as LinkProps[])

vi.mock("@/components/shared/sea-link", () => ({
    SeaLink: (props: LinkProps) => {
        links.push(props)
        return null
    },
}))
vi.mock("@/lib/navigation", () => ({ useRouter: () => ({ push: vi.fn() }), usePathname: () => "/" }))
vi.mock("@/app/(main)/_features/media/_containers/media-preview-modal", () => ({
    useMediaPreviewModal: () => ({ setPreviewModalMediaId: vi.fn() }),
}))
vi.mock("@/app/(main)/_features/media/_containers/anilist-media-entry-modal", () => ({ AnilistMediaEntryModal: () => null }))

function renderCard(props: { onClick?: () => void, onNavigate?: () => void }) {
    renderToString(createElement(MediaEntryCard<"manga">, { type: "manga", media: { id: 5 } as AL_BaseManga, ...props }))
    return links[0]
}

function click(link: LinkProps, init: Partial<MouseEvent> = {}) {
    const event = { button: 0, preventDefault: vi.fn(), ...init } as unknown as MouseEvent
    link.onClick?.(event)
    return event.preventDefault
}

describe("MediaEntryCard link", () => {
    beforeEach(() => {
        links.length = 0
    })

    it("stays a link but handles plain clicks with onNavigate", () => {
        const onNavigate = vi.fn()
        const link = renderCard({ onNavigate })
        expect(link.href).toBe("/manga/entry?id=5")
        expect(click(link)).toHaveBeenCalledOnce()
        expect(onNavigate).toHaveBeenCalledOnce()
    })

    it.each([{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }])(
        "leaves %o clicks to the browser", init => {
            const onNavigate = vi.fn()
            expect(click(renderCard({ onNavigate }), init)).not.toHaveBeenCalled()
            expect(onNavigate).not.toHaveBeenCalled()
        })

    it("is not a link with onClick", () => {
        const onClick = vi.fn()
        const link = renderCard({ onClick })
        expect(link.href).toBeUndefined()
        click(link)
        expect(onClick).toHaveBeenCalledOnce()
    })
})
