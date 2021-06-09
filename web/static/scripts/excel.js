(function () {
  var header = $('#table-header')
  var content = $('#table-content')
  header.on('click', '.table-sheet--name:not(.active)', function () {
    $(this).addClass('active').siblings().removeClass('active')

    content.find('.table-content--sheet.active').removeClass('active')
    content.find('.table-content--sheet[data-sheet=' + this.dataset.sheet + ']').addClass('active')
  })
})()
