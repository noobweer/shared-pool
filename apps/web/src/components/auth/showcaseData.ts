export type DemoTab = 'library' | 'canvas' | 'mcp'

export interface ShowcaseCard {
  id: string
  refTag: string
  shortRef: string
  title: string
  tags: string[]
  meta: string
  art: 'dither' | 'wave' | 'brush'
}

export interface ShowcaseTabMeta {
  id: DemoTab
  label: string
  headline: string
}

export const STAGE_W = 560
export const STAGE_H = 384

export const SHOWCASE_CARDS: ShowcaseCard[] = [
  {
    id: 'split-auth',
    refTag: 'pool:nppsha',
    shortRef: 'nppsha',
    title: 'Split Auth',
    tags: ['auth', 'minimal', 'split-screen'],
    meta: 'Monochrome split sign-in · webp',
    art: 'dither',
  },
  {
    id: 'voice-aura',
    refTag: 'pool:777vzs',
    shortRef: '777vzs',
    title: 'Voice Aura',
    tags: ['auth', 'signup', 'halftone'],
    meta: 'Framed showcase card · webp',
    art: 'wave',
  },
  {
    id: 'type-grid',
    refTag: 'pool:4k9m2a',
    shortRef: '4k9m2a',
    title: 'Type Grid',
    tags: ['canvas', 'minimal', 'sketch'],
    meta: 'Spatial canvas notes · webp',
    art: 'brush',
  },
]

export const SHOWCASE_TABS: ShowcaseTabMeta[] = [
  {
    id: 'library',
    label: 'Library',
    headline: 'Save once. Find any visual reference fast.',
  },
  {
    id: 'canvas',
    label: 'Canvas',
    headline: 'Arrange freely on a quiet spatial board.',
  },
  {
    id: 'mcp',
    label: 'MCP',
    headline: 'Hand pool tags straight to your AI agent.',
  },
]

export const INITIAL_CANVAS_POS = [
  { x: 24, y: 46, z: 2 },
  { x: 340, y: 36, z: 3 },
  { x: 184, y: 212, z: 4 },
]
