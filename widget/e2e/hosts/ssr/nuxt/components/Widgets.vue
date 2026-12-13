<script setup>
// Runs on the server during the render: the import executes the module under Nitro's Node runtime.
import "@nava/records-widget/v2";
</script>
<template>
  <div>
    <nava-my-requests base-url="https://api.test" entity="ticket"></nava-my-requests>
    <nava-raise base-url="https://api.test" entity="ticket"></nava-raise>
  </div>
</template>
