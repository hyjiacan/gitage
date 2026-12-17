(function () {
  var header = $('#table-header')
  var content = $('#table-content')
  header.on('click', '.table-sheet--name:not(.active)', function () {
    $(this).find('.nav-link').addClass('active')
    $(this).siblings().find('.nav-link').removeClass('active')

    content.find('.table-content--sheet.active').removeClass('active')
    content.find('.table-content--sheet[data-sheet=' + this.dataset.sheet + ']').addClass('active')
  })
})()
