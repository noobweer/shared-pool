<script setup lang="ts">
import SolarBookmarkLinear from '~icons/solar/bookmark-linear'
import SolarBookmarkBoldDuotone from '~icons/solar/bookmark-bold-duotone'
import SolarChatRoundLineLinear from '~icons/solar/chat-round-line-linear'
import SolarCodeSquareLinear from '~icons/solar/code-square-linear'
import SolarFolderWithFilesLinear from '~icons/solar/folder-with-files-linear'
import SolarGalleryLinear from '~icons/solar/gallery-linear'
import SolarGalleryBoldDuotone from '~icons/solar/gallery-bold-duotone'
import SolarGlobalLinear from '~icons/solar/global-linear'
import SolarInboxInLinear from '~icons/solar/inbox-in-linear'
import SolarInboxInBoldDuotone from '~icons/solar/inbox-in-bold-duotone'
import SolarLayersLinear from '~icons/solar/layers-linear'
import SolarLayersBoldDuotone from '~icons/solar/layers-bold-duotone'
import SolarMonitorLinear from '~icons/solar/monitor-linear'
import SolarMonitorBoldDuotone from '~icons/solar/monitor-bold-duotone'
import SolarPinLinear from '~icons/solar/pin-linear'
import SolarPlayCircleLinear from '~icons/solar/play-circle-linear'
import SolarSmartphoneLinear from '~icons/solar/smartphone-linear'
import SolarSmartphoneBoldDuotone from '~icons/solar/smartphone-bold-duotone'
import SolarStarLinear from '~icons/solar/star-linear'
import SolarWidgetLinear from '~icons/solar/widget-linear'

defineProps<{
  name: string
  active?: boolean
  size?: string
}>()
</script>

<template>
  <SolarInboxInBoldDuotone
    v-if="name === 'inbox' && active"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarInboxInLinear v-else-if="name === 'inbox'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarSmartphoneBoldDuotone
    v-else-if="name === 'smartphone' && active"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarSmartphoneLinear
    v-else-if="name === 'smartphone'"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarMonitorBoldDuotone
    v-else-if="name === 'monitor' && active"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarMonitorLinear v-else-if="name === 'monitor'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarBookmarkBoldDuotone
    v-else-if="name === 'bookmark' && active"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarBookmarkLinear
    v-else-if="name === 'bookmark'"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarGalleryBoldDuotone
    v-else-if="name === 'image' && active"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarGalleryLinear v-else-if="name === 'image'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarPinLinear v-else-if="name === 'pinterest'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarPlayCircleLinear
    v-else-if="name === 'youtube'"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarChatRoundLineLinear
    v-else-if="name === 'x' || name === 'reddit'"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarGlobalLinear v-else-if="name === 'web'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarCodeSquareLinear v-else-if="name === 'code'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarFolderWithFilesLinear
    v-else-if="name === 'folder'"
    aria-hidden="true"
    :class="size ?? 'size-4'"
  />
  <SolarStarLinear v-else-if="name === 'star'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarWidgetLinear v-else-if="name === 'all'" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarLayersBoldDuotone v-else-if="active" aria-hidden="true" :class="size ?? 'size-4'" />
  <SolarLayersLinear v-else aria-hidden="true" :class="size ?? 'size-4'" />
</template>
