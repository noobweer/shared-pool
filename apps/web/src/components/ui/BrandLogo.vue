<script setup lang="ts">
defineProps<{
  class?: string
}>()
</script>

<template>
  <svg
    viewBox="0 0 32 32"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    aria-hidden="true"
    :class="$props.class"
  >
    <path
      fill="currentColor"
      fill-rule="evenodd"
      clip-rule="evenodd"
      d="M28.5 16C28.5 11.4 24.4 8.2 18.8 8.2C14.7 8.2 11.4 10.2 9.8 13.1L5.8 10.4C4.6 9.6 3.2 10.7 3.8 12.1L5.4 16L3.8 19.9C3.2 21.3 4.6 22.4 5.8 21.6L9.8 18.9C11.4 21.8 14.7 23.8 18.8 23.8C24.4 23.8 28.5 20.6 28.5 16ZM20.2 13.4C19.65 13.4 19.2 13.85 19.2 14.4V16.6C19.2 17.15 19.65 17.6 20.2 17.6C20.75 17.6 21.2 17.15 21.2 16.6V14.4C21.2 13.85 20.75 13.4 20.2 13.4ZM24 13.4C23.45 13.4 23 13.85 23 14.4V16.6C23 17.15 23.45 17.6 24 17.6C24.55 17.6 25 17.15 25 16.6V14.4C25 13.85 24.55 13.4 24 13.4Z"
    />
  </svg>
</template>
