import type { components } from '../../../apicontract/api-types';

export type ProfileModel = Omit<components['schemas']['ProfileDraft'], 'name' | 'kind' | 'args' | 'env'>;
export type ProfileModelField = keyof ProfileModel;
export type ProfileModelSupport = Partial<Record<ProfileModelField, boolean>>;

export const profileModelLabels = {
  model: 'モデル',
  effort: '推論の強さ',
  fast: '高速モード',
} satisfies Record<ProfileModelField, string>;

export const profileModelKeys = Object.keys(profileModelLabels) as ProfileModelField[];

export function profileModelValues(source: ProfileModel, support?: ProfileModelSupport): ProfileModel {
  return Object.fromEntries(profileModelKeys.map((key) => [key, support && !support[key] ? undefined : source[key]]));
}
