import { createStore, Provider } from "jotai"
import { createElement } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, expect, it, vi } from "vitest"
import { vc_isMuted, vc_volume } from "./video-core-atoms"
import { VideoCoreVolumeButton } from "./video-core-control-bar"
import { vc_autoplayMutedAtom, vc_shouldBeMutedAtom, vc_storedMutedAtom, vc_storedVolumeAtom } from "./video-core.atoms"

type ButtonProps = { onMuteToggle: () => void, onVolumeChange: (volume: number) => void }
const rendered = vi.hoisted(() => ({} as { button: ButtonProps }))

vi.mock("@/app/(main)/_features/media-core/media-core-control-bar", async importOriginal => ({
    ...await importOriginal<object>(),
    MediaCoreVolumeButton: (props: ButtonProps) => {
        rendered.button = props
        return null
    },
}))

let store = createStore()
const render = () => renderToString(createElement(Provider, { store }, createElement(VideoCoreVolumeButton)))

beforeEach(() => {
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => undefined })
    store = createStore()
    store.set(vc_storedMutedAtom, false)
    store.set(vc_autoplayMutedAtom, true)
    store.set(vc_isMuted, true)
})

it("unmutes an automatically muted video on the first click", () => {
    render()
    rendered.button.onMuteToggle()
    expect(store.get(vc_shouldBeMutedAtom)).toBe(false)
})

it("unmutes an automatically muted video when the volume is changed", () => {
    render()
    rendered.button.onVolumeChange(0.5)
    expect(store.get(vc_shouldBeMutedAtom)).toBe(false)
})

it("mutes a video with sound", () => {
    store.set(vc_autoplayMutedAtom, false)
    store.set(vc_isMuted, false)
    render()
    rendered.button.onMuteToggle()
    expect(store.get(vc_storedMutedAtom)).toBe(true)
})

it("raises the volume from zero when unmuting", () => {
    store.set(vc_volume, 0)
    store.set(vc_storedVolumeAtom, 0)
    render()
    rendered.button.onMuteToggle()
    expect(store.get(vc_storedVolumeAtom)).toBe(0.1)
})
