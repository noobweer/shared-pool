import createClient from 'openapi-fetch'
import type { paths, components } from './schema'

export type { paths, components }

export type User = components['schemas']['UserDTO']
export type Space = components['schemas']['SpaceDTO']
export type Item = components['schemas']['ItemDTO']
export type Section = components['schemas']['SectionDTO']
export type TagCount = components['schemas']['TagCountDTO']
export type APIToken = components['schemas']['APITokenDTO']
export type Invite = components['schemas']['InviteDTO']
export type TriageSuggestion = components['schemas']['TriageSuggestion']
export type AutoOrganizePlan = components['schemas']['AutoOrganizePlan']
export type ProposedSection = components['schemas']['ProposedSection']

export function createPoolClient(baseUrl = '') {
  return createClient<paths>({
    baseUrl,
    credentials: 'include',
  })
}
