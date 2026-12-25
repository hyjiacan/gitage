<template>
  <div class="admin-toolbar">
    <div class="admin-toolbar-filters inline-form">
      <slot name="filters" />
    </div>
    <div v-if="$slots.actions" class="admin-toolbar-actions actions-row">
      <slot name="actions" />
    </div>
  </div>
</template>
